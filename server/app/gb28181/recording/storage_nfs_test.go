package recording

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/PlakarKorp/go-nfs/export"
	"github.com/PlakarKorp/go-nfs/mount"
	"github.com/PlakarKorp/go-nfs/nfs3"
	"github.com/PlakarKorp/go-nfs/nfs4"
	"github.com/PlakarKorp/go-nfs/rpc"
	"github.com/PlakarKorp/go-nfs/vfs/memfs"
	"github.com/stretchr/testify/require"
)

func TestNFSConfiguration(t *testing.T) {
	for _, host := range []string{"", "http://example.org", "root@host", "-o", "nas:/share", "host:0", "host:99999", "1.2.3.999", "nas,soft", "host\nname", "0.0.0.0"} {
		_, _, e := parseNFSEndpoint(host)
		require.Error(t, e, host)
	}
	p := Pool{Endpoint: "[2001:db8::7]:2049", NFSConfig: &NFSConfig{Version: 4}}
	for _, name := range []string{"", "relative", "/one/../two", "/a\\b", "/a\x00b"} {
		p.Path = name
		require.Error(t, p.configureNFS())
	}
	p.Path = "/video/"
	require.NoError(t, p.configureNFS())
	require.Equal(t, "/video", p.Path)
	require.Equal(t, "[2001:db8::7]:2049", p.Endpoint)
	p.Endpoint = "NAS.Example"
	p.NFSConfig = &NFSConfig{Version: 3, MountPort: 20048, ReservedPort: true}
	require.NoError(t, p.configureNFS())
	require.Equal(t, "nas.example:2049", p.Endpoint)
	c, e := decodeNFS(p.Address)
	require.NoError(t, e)
	require.Equal(t, p.NFSConfig, c)
	for _, invalid := range []*NFSConfig{nil, {Version: 2}, {Version: 4, MountPort: 5}, {Version: 3, MountPort: -1}, {Version: 3, MountPort: 65536}} {
		p.NFSConfig = invalid
		require.Error(t, p.configureNFS())
	}
}

func serveTestNFS(t *testing.T, addr string, tab *export.Table) (*net.TCPAddr, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", addr)
	require.NoError(t, err)
	srv := rpc.NewServer()
	(&mount.Server{Exports: tab}).Register(srv)
	(&nfs3.Server{Exports: tab}).Register(srv)
	(&nfs4.Server{Exports: tab}).Register(srv)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(listener) }()
	stop := func() { _ = srv.Close(); <-done }
	t.Cleanup(stop)
	return listener.Addr().(*net.TCPAddr), stop
}

func TestNFSLifecycle(t *testing.T) {
	for _, version := range []int{3, 4} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			tab := &export.Table{}
			require.NoError(t, tab.Add(&export.Export{Path: "/video", FS: memfs.New(uint32(os.Getuid()), uint32(os.Getgid())), Squash: export.SquashNone}))
			addr, stop := serveTestNFS(t, "127.0.0.1:0", tab)
			testNFSRecording(t, version, addr.String(), addr.Port, func() func() {
				stop()
				return func() { serveTestNFS(t, addr.String(), tab) }
			})
		})
	}
}

// Optional interoperability test. Only point this at a disposable /video export.
func TestNFSExternal(t *testing.T) {
	endpoint := os.Getenv("UVP_TEST_NFS_ENDPOINT")
	if endpoint == "" {
		t.Skip("no isolated NFS export configured")
	}
	var port int
	if raw := os.Getenv("UVP_TEST_NFS_MOUNT_PORT"); raw != "" {
		var err error
		port, err = strconv.Atoi(raw)
		require.NoError(t, err)
	}
	for _, version := range []int{3, 4} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) { testNFSRecording(t, version, endpoint, port, nil) })
	}
}

func testNFSRecording(t *testing.T, version int, endpoint string, port int, disconnect func() func()) {
	s, r, del := storageFixture(t)
	s.cipher = nil
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cfg := &NFSConfig{Version: version}
	if version == 3 {
		cfg.MountPort = port
	}
	in := PoolInput{Pool: Pool{Name: "NFS", Kind: NFS, Endpoint: endpoint, Path: "/video", Capacity: 2, Threshold: 85, NFSConfig: cfg}}
	probe, err := s.SavePool(ctx, in, true)
	require.NoError(t, err)
	require.Zero(t, probe.ID)
	p, err := s.SavePool(ctx, in, false)
	require.NoError(t, err)
	require.NotEmpty(t, p.VolumeID)
	view, err := s.Overview(ctx, 3)
	require.NoError(t, err)
	require.Len(t, view.Pools, 1)
	require.Equal(t, cfg, view.Pools[0].NFSConfig)
	require.True(t, view.Pools[0].NFSHealth.Online)
	edit := PoolInput{Pool: view.Pools[0]}
	edit.Path = "/other"
	_, err = s.SavePool(ctx, edit, false)
	require.ErrorContains(t, err, "不可更换")
	_, err = s.SavePolicy(ctx, Policy{Name: "invalid", Mode: RemoteOnly, RemoteID: p.ID, RemoteDays: 1})
	require.Error(t, err)
	j := indexFixture(t, s, r, Policy{Name: "NFS", LocalID: p.ID, LocalDays: 5})
	if disconnect != nil {
		restore := disconnect()
		require.Error(t, s.process(ctx, j, false))
		require.Empty(t, del.deleted)
		view, err = s.Overview(ctx, 3)
		require.NoError(t, err)
		require.False(t, view.Pools[0].NFSHealth.Online)
		restore()
		require.NoError(t, s.Action(ctx, j.FileID, "retry"))
	}
	d, err := s.open(ctx, p.ID)
	require.NoError(t, err)
	defer d.close()
	marker := ".volume-" + p.VolumeID
	require.NoError(t, d.remove(ctx, marker))
	require.Error(t, s.process(ctx, j, false))
	require.Empty(t, del.deleted)
	require.NoError(t, d.put(ctx, marker, bytes.NewBufferString(p.VolumeID), int64(len(p.VolumeID))))
	require.NoError(t, s.Action(ctx, j.FileID, "retry"))
	require.NoError(t, s.process(ctx, j, false))
	j, err = s.job(ctx, j.FileID)
	require.NoError(t, err)
	require.Equal(t, 1, j.LocalReady)
	require.Equal(t, 1, j.Released)
	require.Len(t, del.deleted, 1)
	reader := replicaReader{storage: s, job: j}
	for br, want := range map[string]string{"": "0123456789", "bytes=2-5": "2345"} {
		resp, e := reader.DownloadFile(ctx, "", br)
		require.NoError(t, e)
		b, e := io.ReadAll(resp.Body)
		require.NoError(t, e)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, want, string(b))
	}
	// Cross the 1 MiB write boundary and request only a small slice straddling it.
	payload := bytes.Repeat([]byte("uvp1234567"), 105000)
	key := j.ObjectName + ".large"
	require.NoError(t, d.put(ctx, key, bytes.NewReader(payload), int64(len(payload))))
	const offset = (1 << 20) - 13
	body, err := d.get(ctx, key, offset, 127, true)
	require.NoError(t, err)
	slice, err := io.ReadAll(body)
	require.NoError(t, body.Close())
	require.NoError(t, err)
	require.Equal(t, payload[offset:offset+127], slice)
	require.NoError(t, d.remove(ctx, key))
	require.Error(t, d.put(ctx, j.ObjectName, bytes.NewBufferString("short"), 10))
	require.NoError(t, s.verify(ctx, d, &j, j.Digest))
	require.NoError(t, s.process(ctx, j, true))
	_, err = d.get(ctx, j.ObjectName, 0, 10, false)
	require.Error(t, err)
	require.NoError(t, d.remove(ctx, marker))
}
