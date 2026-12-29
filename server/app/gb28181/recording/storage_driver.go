package recording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/securestore"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm"
)

type target struct {
	pool Pool
	root *os.Root
	nfs  *nfsSession
	s3   *minio.Core
	oss  *oss.Bucket
}

var objectTransport = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 90 * time.Second
	t.DisableCompression = true
	return t
}()

func (s *Storage) destination(ctx context.Context, p Pool) (*target, error) {
	d := &target{pool: p}
	if p.Kind == NFS {
		session, err := connectNFS(ctx, p)
		if ctx.Err() == nil && p.ID != 0 {
			s.setNFSHealth(p.ID, err == nil)
		}
		if err != nil {
			return nil, err
		}
		d.nfs = session
		return d, nil
	}
	if p.Kind == Disk || p.Kind == NAS {
		r, e := os.OpenRoot(p.Path)
		if e != nil {
			return nil, e
		}
		d.root = r
		// A missing mount may leave a writable empty directory on the host.
		if p.ID != 0 {
			marker, err := r.ReadFile(d.key(".volume-" + p.VolumeID))
			if err != nil || p.VolumeID == "" || string(marker) != p.VolumeID {
				d.close()
				return nil, errors.New("存储目录标识不匹配，请检查挂载")
			}
		}
		return d, nil
	}
	if !isObjectStore(p.Kind) {
		return nil, errors.New("未知存储类型")
	}
	var env securestore.Envelope
	var pair [2]string
	if s.cipher == nil || json.Unmarshal([]byte(p.Credentials), &env) != nil {
		return nil, securestore.ErrKeyUnavailable
	}
	plain, e := s.cipher.Decrypt("storage:"+p.Endpoint+"/"+p.Bucket, env)
	if e != nil || json.Unmarshal(plain, &pair) != nil {
		return nil, securestore.ErrKeyUnavailable
	}
	if p.Kind == OSS {
		c, e := oss.New(p.Endpoint, pair[0], pair[1], oss.AuthVersion(oss.AuthV4), oss.Region(p.Region), oss.HTTPClient(&http.Client{Transport: s.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}))
		if e != nil {
			return nil, e
		}
		d.oss, e = c.Bucket(p.Bucket)
		return d, e
	}
	u, e := url.Parse(p.Endpoint)
	if e != nil {
		return nil, e
	}
	lookup := minio.BucketLookupPath
	if p.Address == "Virtual-hosted" {
		lookup = minio.BucketLookupDNS
	}
	d.s3, e = minio.NewCore(u.Host, &minio.Options{Creds: credentials.NewStaticV4(pair[0], pair[1], ""), Secure: u.Scheme == "https", Region: p.Region, BucketLookup: lookup, Transport: s.transport})
	return d, e
}

func (d *target) close() {
	if d.nfs != nil {
		d.nfs.close()
	}
	if d.root != nil {
		_ = d.root.Close()
	}
}

func (d *target) key(name string) string {
	if d.nfs != nil {
		return path.Join("uvp-storage", name)
	}
	if d.root != nil {
		return filepath.FromSlash(path.Join("uvp-storage", name))
	}
	return path.Join(d.pool.Path, "uvp-storage", name)
}

func (d *target) put(ctx context.Context, name string, r io.Reader, size int64) error {
	key := d.key(name)
	switch {
	case d.nfs != nil:
		return d.nfs.put(ctx, key, r, size)
	case d.s3 != nil:
		_, err := d.s3.Client.PutObject(ctx, d.pool.Bucket, key, r, size, minio.PutObjectOptions{ContentType: "video/mp4", PartSize: 16 << 20, NumThreads: 1})
		return err
	case d.oss != nil:
		if size <= 64<<20 {
			return d.oss.PutObject(key, r, oss.ContentLength(size), oss.ContentType("video/mp4"), oss.WithContext(ctx))
		}
		return d.putOSSParts(ctx, key, r, size, max(16<<20, (size+9999)/10000))
	default:
		if err := d.root.MkdirAll(filepath.Dir(key), 0750); err != nil {
			return err
		}
		tmp := key + "." + uuid.NewString() + ".part"
		f, e := d.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		defer func() { _ = d.root.Remove(tmp) }()
		n, e := io.Copy(f, io.LimitReader(r, size+1))
		if e == nil {
			e = f.Sync()
		}
		ce := f.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if n != size {
			return io.ErrUnexpectedEOF
		}
		return d.root.Rename(tmp, key)
	}
}

// Stream parts sequentially so a large recording does not need local staging.
func (d *target) putOSSParts(ctx context.Context, key string, r io.Reader, size, partSize int64) error {
	upload, err := d.oss.InitiateMultipartUpload(key, oss.ContentType("video/mp4"), oss.WithContext(ctx))
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			_ = d.oss.AbortMultipartUpload(upload, oss.WithContext(cleanup))
		}
	}()
	parts := make([]oss.UploadPart, 0, (size+partSize-1)/partSize)
	for left := size; left > 0; left -= partSize {
		part, e := d.oss.UploadPart(upload, r, min(partSize, left), len(parts)+1, oss.WithContext(ctx))
		if e != nil {
			return e
		}
		parts = append(parts, part)
	}
	_, err = d.oss.CompleteMultipartUpload(upload, parts, oss.WithContext(ctx))
	complete = err == nil
	return err
}

type partReader struct {
	io.Reader
	io.Closer
}

func (d *target) get(ctx context.Context, name string, start, size int64, ranged bool) (io.ReadCloser, error) {
	key := d.key(name)
	var body io.ReadCloser
	var hdr http.Header
	var err error
	switch {
	case d.nfs != nil:
		return d.nfs.get(ctx, key, start, size, ranged)
	case d.s3 != nil:
		opts := minio.GetObjectOptions{}
		if ranged {
			opts.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+size-1))
		}
		body, _, hdr, err = d.s3.GetObject(ctx, d.pool.Bucket, key, opts)
	case d.oss != nil:
		opts := []oss.Option{oss.WithContext(ctx), oss.GetResponseHeader(&hdr)}
		if ranged {
			opts = append(opts, oss.Range(start, start+size-1))
		}
		body, err = d.oss.GetObject(key, opts...)
	default:
		f, e := d.root.Open(key)
		if e != nil {
			return nil, e
		}
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() || st.Size() < start+size || (!ranged && st.Size() != size) {
			_ = f.Close()
			return nil, io.ErrUnexpectedEOF
		}
		return partReader{io.NewSectionReader(f, start, size), f}, nil
	}
	if err != nil {
		return nil, err
	}
	if (ranged && !strings.HasPrefix(hdr.Get("Content-Range"), fmt.Sprintf("bytes %d-%d/", start, start+size-1))) || (hdr.Get("Content-Length") != "" && hdr.Get("Content-Length") != strconv.FormatInt(size, 10)) {
		_ = body.Close()
		return nil, io.ErrUnexpectedEOF
	}
	return body, nil
}

func (d *target) remove(ctx context.Context, name string) error {
	key := d.key(name)
	switch {
	case d.nfs != nil:
		return d.nfs.remove(ctx, key)
	case d.s3 != nil:
		return d.s3.RemoveObject(ctx, d.pool.Bucket, key, minio.RemoveObjectOptions{})
	case d.oss != nil:
		return d.oss.DeleteObject(key, oss.WithContext(ctx))
	default:
		err := d.root.Remove(key)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
}

type replicaReader struct {
	storage  *Storage
	job      StorageJob
	original ContentDownloader
}

func (r replicaReader) DownloadFile(ctx context.Context, filePath, br string) (*zlm.DownloadResponse, error) {
	j := r.job
	if r.original != nil && j.Released == 0 {
		resp, err := r.original.DownloadFile(ctx, filePath, br)
		if err == nil && resp != nil && validateContentStatus(resp.StatusCode, br != "") == nil {
			return resp, nil
		}
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
	start, end := int64(0), j.SizeBytes-1
	status := 200
	h := http.Header{"Content-Type": {"video/mp4"}, "Accept-Ranges": {"bytes"}}
	if br != "" {
		n := uint64(j.SizeBytes)
		if validateSingleRange(br, &n) != nil {
			return nil, ErrContentRangeInvalid
		}
		a, b, _ := strings.Cut(strings.TrimPrefix(br, "bytes="), "-")
		start, _ = strconv.ParseInt(a, 10, 64)
		if b != "" {
			end, _ = strconv.ParseInt(b, 10, 64)
		}
		status = 206
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, j.SizeBytes))
	}
	size := end - start + 1
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	for _, id := range j.readyPools() {
		d, e := r.storage.open(ctx, id)
		if e != nil {
			continue
		}
		body, e := d.get(ctx, j.ObjectName, start, size, br != "")
		if e != nil {
			d.close()
			continue
		}
		if d.nfs != nil {
			// The session must outlive the downstream HTTP response body.
			body = &nfsResponseBody{ReadCloser: body, session: d.nfs}
		} else {
			d.close()
		}
		return &zlm.DownloadResponse{StatusCode: status, Header: h, Body: body}, nil
	}
	return nil, ErrContentUpstream
}

func (j StorageJob) readyPools() []uint64 {
	var ids []uint64
	if j.LocalReady == 1 {
		ids = append(ids, j.LocalID)
	}
	if j.RemoteReady == 1 {
		ids = append(ids, j.RemoteID)
	}
	return ids
}

func (s *Storage) open(ctx context.Context, id uint64) (*target, error) {
	p, e := loadRow[Pool](s.db.WithContext(ctx), id)
	if e != nil {
		return nil, e
	}
	return s.destination(ctx, p)
}
