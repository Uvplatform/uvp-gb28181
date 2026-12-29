package recording

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/PlakarKorp/go-nfs/nfs3"
	"github.com/PlakarKorp/go-nfs/nfs4"
	"github.com/google/uuid"
)

type NFSConfig struct {
	Version      int  `json:"version"`
	MountPort    int  `json:"mountPort"`
	ReservedPort bool `json:"reservedPort"`
}

// Keep protocol addressing in the existing 32-byte address column. The API
// exposes typed fields, never a user-provided option string.
func (c NFSConfig) address() string {
	return fmt.Sprintf("v%d:%d:%t", c.Version, c.MountPort, c.ReservedPort)
}

func (c *NFSConfig) valid() bool {
	return c != nil && ((c.Version == 3 && c.MountPort >= 0 && c.MountPort <= 65535) || (c.Version == 4 && c.MountPort == 0))
}

func decodeNFS(address string) (*NFSConfig, error) {
	var c NFSConfig
	if _, err := fmt.Sscanf(address, "v%d:%d:%t", &c.Version, &c.MountPort, &c.ReservedPort); err != nil || !c.valid() || c.address() != address {
		return nil, errors.New("NFS 版本或挂载服务端口无效")
	}
	return &c, nil
}

func parseNFSEndpoint(endpoint string) (string, int, error) {
	invalid := errors.New("请填写 NFS 服务器 IP 或域名，可附带端口")
	host, port := endpoint, 2049
	if _, err := netip.ParseAddr(host); err != nil && strings.Contains(host, ":") {
		h, p, e := net.SplitHostPort(endpoint)
		v, pe := strconv.ParseUint(p, 10, 16)
		if e != nil || pe != nil || v == 0 {
			return "", 0, invalid
		}
		host, port = h, int(v)
	}
	if ip, e := netip.ParseAddr(host); e == nil {
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			return "", 0, invalid
		}
		return ip.String(), port, nil
	}
	if len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return "", 0, invalid
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", 0, invalid
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return "", 0, invalid
			}
		}
	}
	return strings.ToLower(host), port, nil
}

func (p *Pool) configureNFS() error {
	host, port, err := parseNFSEndpoint(strings.TrimSpace(p.Endpoint))
	if err != nil {
		return err
	}
	if !p.NFSConfig.valid() {
		return errors.New("请选择 NFSv3 或 NFSv4，并检查挂载服务端口")
	}
	p.Path = strings.TrimSpace(p.Path)
	if !path.IsAbs(p.Path) || strings.Contains(p.Path, "\\") || strings.IndexFunc(p.Path, unicode.IsControl) >= 0 {
		return errors.New("请填写以 / 开头的 NFS 共享路径")
	}
	for _, part := range strings.Split(p.Path, "/") {
		if part == ".." || part == "." || len(part) > 255 {
			return errors.New("NFS 共享路径无效")
		}
	}
	p.Path = path.Clean(p.Path)
	p.Endpoint = net.JoinHostPort(host, strconv.Itoa(port))
	p.Region, p.Bucket, p.Address = "", "", p.NFSConfig.address()
	return nil
}

type nfsFile interface {
	fs.File
	io.ReaderAt
	io.Writer
	Sync() error
}

type nfsFS interface {
	MkdirAll(context.Context, string, fs.FileMode) error
	Rename(context.Context, string, string) error
	Remove(context.Context, string) error
	Close(context.Context) error
}

type nfsSession struct {
	nfsFS
	openFile func(context.Context, string, int, fs.FileMode) (nfsFile, error)
}

// Both clients expose the same operations with different concrete file types.
func newNFSSession[F nfsFile](volume nfsFS, open func(context.Context, string, int, fs.FileMode) (F, error)) *nfsSession {
	return &nfsSession{volume, func(ctx context.Context, key string, flags int, perm fs.FileMode) (nfsFile, error) {
		return open(ctx, key, flags, perm)
	}}
}

func connectNFS(parent context.Context, p Pool) (*nfsSession, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	config, err := decodeNFS(p.Address)
	if err != nil {
		return nil, err
	}
	host, port, err := parseNFSEndpoint(p.Endpoint)
	if err != nil {
		return nil, err
	}
	var s *nfsSession
	if config.Version == 3 {
		volume, e := nfs3.Mount(ctx, host, p.Path, &nfs3.Options{NFSPort: port, MountPort: config.MountPort, ReservedPort: config.ReservedPort})
		if e != nil {
			return nil, errors.New("NFSv3 连接失败，请检查共享路径、客户端授权、NFS 和 mountd 端口")
		}
		s = newNFSSession(volume, volume.OpenFile)
	} else {
		volume, e := nfs4.Mount(ctx, host, p.Path, &nfs4.Options{Port: port, ReservedPort: config.ReservedPort, NoLayouts: true})
		if e != nil {
			return nil, errors.New("NFSv4 连接失败，请检查服务地址、共享路径和客户端授权")
		}
		s = newNFSSession(volume, volume.OpenFile)
	}
	if p.ID != 0 && !s.matchesVolume(ctx, p.VolumeID) {
		s.close()
		return nil, errors.New("NFS 存储标识无法验证，请检查网络、共享路径与读取权限")
	}
	return s, nil
}

func (s *nfsSession) matchesVolume(ctx context.Context, id string) bool {
	if uuid.Validate(id) != nil {
		return false
	}
	body, err := s.get(ctx, "uvp-storage/.volume-"+id, 0, int64(len(id)), false)
	if err != nil {
		return false
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	return err == nil && string(data) == id
}

func (s *nfsSession) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.Close(ctx)
}

type nfsResponseBody struct {
	io.ReadCloser
	session *nfsSession
}

func (b *nfsResponseBody) Close() error {
	defer b.session.close()
	return b.ReadCloser.Close()
}

func (s *nfsSession) put(ctx context.Context, key string, r io.Reader, size int64) error {
	if err := s.MkdirAll(ctx, path.Dir(key), 0750); err != nil {
		return err
	}
	tmp := key + "." + uuid.NewString() + ".part"
	f, err := s.openFile(ctx, tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = s.Remove(cleanup, tmp)
		}
	}()
	// Coalesce small HTTP reads into bounded NFS writes. Never stage the
	// entire recording in memory or on the UVP host.
	writer := bufio.NewWriterSize(f, int(min(size, 1<<20)))
	n, err := io.Copy(writer, io.LimitReader(r, size+1))
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = writer.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	err = s.Rename(ctx, tmp, key)
	published = err == nil
	return err
}

func (s *nfsSession) get(ctx context.Context, key string, start, size int64, ranged bool) (io.ReadCloser, error) {
	f, err := s.openFile(ctx, key, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < start+size || (!ranged && st.Size() != size) {
		_ = f.Close()
		return nil, io.ErrUnexpectedEOF
	}
	section := io.NewSectionReader(f, start, size)
	return partReader{bufio.NewReaderSize(section, int(min(size, 256<<10))), f}, nil
}

func (s *nfsSession) remove(ctx context.Context, key string) error {
	err := s.Remove(ctx, key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

type NFSHealth struct {
	Online    bool      `json:"online"`
	CheckedAt time.Time `json:"checkedAt"`
}

func (s *Storage) setNFSHealth(id uint64, online bool) {
	s.nfsHealth.Store(id, &NFSHealth{Online: online, CheckedAt: time.Now()})
}

// Check the marker in the background. Overview never blocks on remote I/O.
func (s *Storage) monitorNFS(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		var pools []Pool
		if s.db.WithContext(ctx).Where("kind = ?", NFS).Find(&pools).Error == nil {
			for _, p := range pools {
				if ctx.Err() != nil {
					return
				}
				if d, err := s.destination(ctx, p); err == nil {
					d.close()
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
