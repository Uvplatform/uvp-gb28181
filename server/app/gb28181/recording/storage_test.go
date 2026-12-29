package recording

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/securestore"
	"uvplatform.com/uvp-gb28181/app/gb28181/models"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
	migrationsfs "uvplatform.com/uvp-gb28181/resource/database/gb28181"
)

func storageFixture(t *testing.T) (*Storage, *GormRepo, *catalogDeleteClient) {
	t.Helper()
	db := newRepoTestDB(t)
	require.NoError(t, db.AutoMigrate(&models.GbRecordingPlan{}, &models.GbRecordingPlanBinding{}))
	sql, err := migrationsfs.FS.ReadFile("migrations/2026-12-27-storage-center-sqlite.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(strings.Split(string(sql), "INSERT INTO sys_menu")[0]).Error)
	key, err := securestore.NewCipher(bytes.Repeat([]byte("s"), 32), "v1")
	require.NoError(t, err)
	s := NewStorage(db, key)
	r := NewGormRepo(db)
	r.SetStorage(s)
	del := &catalogDeleteClient{}
	signer, err := NewCapabilitySigner(bytes.Repeat([]byte("z"), 32), "v1")
	require.NoError(t, err)
	s.catalog = NewCatalogService(CatalogServiceConfig{Repo: r, Storage: s, Nodes: catalogTestNodes{map[int64]*node.Node{1: {ID: 1, Host: "host", APIPort: 80, APISecret: "abc"}}}, Signer: signer,
		ResolveAccess:   func(context.Context, uint) (CatalogAccess, error) { return CatalogAccess{FullAccess: true}, nil },
		CheckPermission: func(context.Context, uint, string, string) (bool, error) { return true, nil },
		NewFileClient:   func(*node.Node) CatalogFileClient { return del }, NewDownloader: func(*node.Node) ContentDownloader {
			return contentDownloaderFunc(func(context.Context, string, string) (*zlm.DownloadResponse, error) {
				return &zlm.DownloadResponse{StatusCode: 200, Header: http.Header{"Content-Length": {"10"}}, Body: io.NopCloser(strings.NewReader("0123456789"))}, nil
			})
		}})
	return s, r, del
}

func indexFixture(t *testing.T, s *Storage, r *GormRepo, p Policy) StorageJob {
	t.Helper()
	ctx := context.Background()
	db := s.db
	require.NoError(t, db.Create(&models.GbRecordingPlan{ID: 1, OwnerDeptID: 3, Name: "plan"}).Error)
	require.NoError(t, db.Create(&models.GbRecordingPlanBinding{ChannelID: 9, PlanID: 1, AssignedAt: time.Now().Add(-time.Hour)}).Error)
	saved, err := s.SavePolicy(ctx, p)
	require.NoError(t, err)
	items := []PlanStorage{{PlanID: 1, PolicyID: saved.ID, SliceMinutes: 5}}
	require.Error(t, s.Bind(ctx, 4, items))
	require.NoError(t, s.Bind(ctx, 3, items))
	event := RecordMP4Event{App: "rtp", VHost: "live", Stream: "s", FileName: "1.mp4", FilePath: "/rec/1.mp4", FileSize: 10, TimeLen: 600, StartTime: time.Now().Add(time.Second)}
	// An incomplete reconcile entry must not trigger an early copy/deletion,
	// and it must not suppress the job when the hook arrives.
	partial := &models.GbRecordingFile{NodeID: 1, ChannelID: 9, FilePath: event.FilePath, FileName: event.FileName, MetadataState: models.RecordingMetadataPartial, StartTime: &event.StartTime}
	_, _, err = r.UpsertCatalogFile(ctx, partial)
	require.NoError(t, err)
	require.NoError(t, r.indexStorage(db, partial, time.Now()))
	var n int64
	require.NoError(t, db.Model(&StorageJob{}).Count(&n).Error)
	require.Zero(t, n)
	for range 2 {
		require.NoError(t, r.UpsertCompleteFile(ctx, RecordingFileAttribution{NodeID: 1, ChannelID: 9}, event))
	}
	var jobs []StorageJob
	require.NoError(t, db.Find(&jobs).Error)
	require.Len(t, jobs, 1)
	require.NotZero(t, jobs[0].FileID)
	rows, err := r.ListCatalogFilesForRetention(ctx, time.Now().AddDate(1, 0, 0), 0, 50)
	require.NoError(t, err)
	require.Empty(t, rows)
	return jobs[0]
}

func TestStorageLocalLifecycle(t *testing.T) {
	s, r, del := storageFixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	p, err := s.SavePool(ctx, PoolInput{Pool: Pool{Name: "disk", Path: dir, Capacity: 1, Threshold: 80}}, false)
	require.NoError(t, err)
	j := indexFixture(t, s, r, Policy{Name: "local", LocalID: p.ID, LocalDays: 5})
	require.NoError(t, s.Action(ctx, j.FileID, "pause"))
	require.Error(t, s.process(ctx, j, false))
	require.Empty(t, del.deleted)
	require.NoError(t, s.Action(ctx, j.FileID, "retry"))
	require.NoError(t, s.process(ctx, j, false))
	j, err = s.job(ctx, j.FileID)
	require.NoError(t, err)
	require.Equal(t, 1, j.Released)
	require.Equal(t, 1, j.LocalReady)
	require.Len(t, del.deleted, 1)
	file := filepath.Join(dir, "uvp-storage", j.ObjectName)
	b, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, "0123456789", string(b))
	s.catalog.nodes = catalogTestNodes{}
	page, err := s.catalog.ListFiles(ctx, 1, FileQuery{Availability: AvailabilityAvailable})
	require.NoError(t, err)
	require.Len(t, page.List, 1)
	require.True(t, page.List[0].Storage.Local)
	grant, e := s.catalog.IssueAccess(ctx, 1, j.FileID, CapabilityModePlay)
	require.NoError(t, e)
	recorder := httptest.NewRecorder()
	require.NoError(t, s.catalog.StreamContent(ctx, recorder, page.List[0].ID, grant.Capability, "bytes=1-3"))
	require.Equal(t, 206, recorder.Code)
	require.Equal(t, "123", recorder.Body.String())
	s.sample(ctx, time.Now())
	view, e := s.Overview(ctx, 3)
	require.NoError(t, e)
	require.Len(t, view.Plans, 1)
	require.Equal(t, int64(10), view.Pools[0].Used)
	require.Equal(t, int64(10), view.Days[0].UsedBytes)
	_, e = s.catalog.DeleteFile(ctx, 1, j.FileID)
	require.NoError(t, e)
	_, e = os.Stat(file)
	require.ErrorIs(t, e, os.ErrNotExist)
}

func TestStorageFailedCopyProtectsSource(t *testing.T) {
	s, r, del := storageFixture(t)
	p := Pool{Name: "missing", Path: filepath.Join(t.TempDir(), "absent")}
	require.NoError(t, s.db.Create(&p).Error)
	j := indexFixture(t, s, r, Policy{Name: "nas", LocalID: p.ID, LocalDays: 7})
	require.Error(t, s.process(context.Background(), j, false))
	require.Empty(t, del.deleted)
	j, e := s.job(context.Background(), j.FileID)
	require.NoError(t, e)
	require.Equal(t, "failed", j.State)
	require.Zero(t, j.Released)
	require.Error(t, s.process(context.Background(), j, false))
}

func TestStorageS3Emulator(t *testing.T) {
	if os.Getenv("UVP_TEST_LOCAL_S3") != "1" {
		t.Skip("requires a local S3 emulator with uvp-test bucket on port 39243")
	}
	s, r, del := storageFixture(t)
	ctx := context.Background()
	in := PoolInput{Pool: Pool{Name: "demo", Kind: S3, Endpoint: "http://127.0.0.1:39243", Region: "us-east-1", Address: "Path-style", Bucket: "uvp-test", Capacity: 2, Threshold: 80}, AccessKey: "testing", Secret: "not-a-real-key"}
	p, err := s.SavePool(ctx, in, false)
	require.NoError(t, err)
	require.NotContains(t, p.Credentials, in.Secret)
	raw, _ := json.Marshal(p)
	require.NotContains(t, string(raw), in.Secret)
	require.NotContains(t, string(raw), p.Credentials)
	j := indexFixture(t, s, r, Policy{Name: "archive", Mode: RemoteOnly, RemoteID: p.ID, RemoteDays: 5})
	j.EndAt = time.Now().Add(-time.Hour)
	j.TransferAt = j.EndAt
	require.NoError(t, s.process(ctx, j, false))
	require.Len(t, del.deleted, 1)
	j, err = s.job(ctx, j.FileID)
	require.NoError(t, err)
	require.Equal(t, 1, j.RemoteReady)
	require.Equal(t, 1, j.Released)
	for _, part := range []string{"", "bytes=0-0", "bytes=3-"} {
		resp, e := (replicaReader{s, j, nil}).DownloadFile(ctx, "", part)
		require.NoError(t, e)
		b, e := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, e)
		require.Equal(t, map[string]string{"": "0123456789", "bytes=0-0": "0", "bytes=3-": "3456789"}[part], string(b))
	}
	_, err = s.catalog.DeleteFile(ctx, 1, j.FileID)
	require.NoError(t, err)
}

func TestStorageMountLossAndPause(t *testing.T) {
	s, r, del := storageFixture(t)
	ctx := context.Background()
	view, err := s.Overview(ctx, 3)
	require.NoError(t, err)
	require.NotNil(t, view.Plans)
	dir := t.TempDir()
	in := PoolInput{Pool: Pool{Name: "NAS", Kind: NAS, Path: dir, Capacity: 1, Threshold: 80}}
	p, err := s.SavePool(ctx, in, false)
	require.NoError(t, err)
	j := indexFixture(t, s, r, Policy{Name: "local", LocalID: p.ID, LocalDays: 5})
	require.NoError(t, s.Action(ctx, j.FileID, "pause"))
	require.Error(t, s.checkpoint(ctx, &j))
	require.NoError(t, s.Action(ctx, j.FileID, "retry"))
	require.NoError(t, os.Rename(filepath.Join(dir, "uvp-storage"), filepath.Join(dir, "offline")))
	require.Error(t, s.process(ctx, j, false))
	require.NoDirExists(t, filepath.Join(dir, "uvp-storage"))
	require.Empty(t, del.deleted)
	require.NoError(t, os.Rename(filepath.Join(dir, "offline"), filepath.Join(dir, "uvp-storage")))
	require.NoError(t, s.Action(ctx, j.FileID, "retry"))
	del.err = io.ErrClosedPipe
	require.Error(t, s.process(ctx, j, false))
	j, err = s.job(ctx, j.FileID)
	require.NoError(t, err)
	require.Equal(t, 1, j.LocalReady)
	require.Zero(t, j.Released)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "uvp-storage", j.ObjectName), []byte("corruption"), 0600))
	require.NoError(t, s.Action(ctx, j.FileID, "retry"))
	j.State = "queued"
	del.err = nil
	before := len(del.deleted)
	require.Error(t, s.process(ctx, j, false))
	require.Len(t, del.deleted, before)
}

func TestStorageOSSTiered(t *testing.T) {
	s, r, del := storageFixture(t)
	ctx := context.Background()
	var mu sync.Mutex
	objects := map[string][]byte{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if !strings.HasPrefix(req.Header.Get("Authorization"), "OSS4-HMAC-SHA256") {
			http.Error(w, "missing v4 signature", http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		key := req.URL.Path
		switch req.Method {
		case "PUT":
			b, e := io.ReadAll(req.Body)
			if e != nil {
				http.Error(w, "read failed", 400)
				return
			}
			objects[key] = b
			w.Header().Set("ETag", `"demo"`)
		case "GET":
			b, ok := objects[key]
			if !ok {
				http.NotFound(w, req)
				return
			}
			http.ServeContent(w, req, "test.mp4", time.Time{}, bytes.NewReader(b))
		case "DELETE":
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unsupported", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	s.transport = server.Client().Transport
	p, err := s.SavePool(ctx, PoolInput{Pool: Pool{Name: "oss", Kind: OSS, Endpoint: server.URL, Bucket: "uvp-test", Region: "cn-hangzhou", Capacity: 1, Threshold: 90}, AccessKey: "testing", Secret: "dummy"}, false)
	require.NoError(t, err)
	j := indexFixture(t, s, r, Policy{Name: "tier", Mode: Tiered, LocalDays: 2, RemoteID: p.ID, RemoteDays: 10, DelayDays: 1})
	require.NoError(t, s.process(ctx, j, false))
	j, err = s.job(ctx, j.FileID)
	require.NoError(t, err)
	require.Equal(t, "queued", j.State)
	require.Zero(t, j.RemoteReady)
	runAtAge := func(days int) error {
		j.EndAt = time.Now().AddDate(0, 0, -days).Add(-time.Minute)
		j.TransferAt = j.EndAt.AddDate(0, 0, 1)
		require.NoError(t, s.db.Model(&j).Update("next_at", time.Now().Add(-time.Minute)).Error)
		e := s.process(ctx, j, false)
		j, err = s.job(ctx, j.FileID)
		require.NoError(t, err)
		return e
	}
	require.NoError(t, runAtAge(1))
	require.Equal(t, 1, j.RemoteReady)
	require.Empty(t, del.deleted)
	resp, e := (replicaReader{s, j, nil}).DownloadFile(ctx, "", "bytes=2-4")
	require.NoError(t, e)
	body, e := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, e)
	require.Equal(t, "234", string(body))
	mu.Lock()
	for key := range objects {
		objects[key] = []byte("corruption")
	}
	mu.Unlock()
	require.Error(t, runAtAge(2))
	require.Empty(t, del.deleted)
	require.Zero(t, j.RemoteReady)
	require.NoError(t, runAtAge(2))
	require.Len(t, del.deleted, 1)
	require.Equal(t, 1, j.Released)
	require.NoError(t, runAtAge(11))
	require.Zero(t, j.FileID)
	mu.Lock()
	defer mu.Unlock()
	require.Empty(t, objects)
}

func TestStorageOSSMultipart(t *testing.T) {
	s, _, _ := storageFixture(t)
	var mu sync.Mutex
	var parts []string
	var aborted, completed bool
	var probe []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		q := req.URL.Query()
		switch {
		case req.Method == "POST" && q.Has("uploads"):
			_, _ = io.WriteString(w, "<InitiateMultipartUploadResult><Bucket>uvp-test</Bucket><Key>clip.mp4</Key><UploadId>test</UploadId></InitiateMultipartUploadResult>")
		case !q.Has("uploadId"):
			if req.Method == "PUT" {
				probe, _ = io.ReadAll(req.Body)
			}
			if req.Method == "GET" {
				_, _ = w.Write(probe)
			}
			if req.Method == "DELETE" {
				w.WriteHeader(204)
			}
		case q.Get("uploadId") != "test":
			http.Error(w, "unknown upload", 400)
		case req.Method == "PUT":
			b, _ := io.ReadAll(req.Body)
			if string(b) == "fail" {
				http.Error(w, "write failed", http.StatusForbidden)
				return
			}
			parts = append(parts, string(b))
			w.Header().Set("ETag", `"part"`)
		case req.Method == "POST":
			completed = true
			_, _ = io.WriteString(w, "<CompleteMultipartUploadResult><Key>clip.mp4</Key></CompleteMultipartUploadResult>")
		case req.Method == "DELETE":
			aborted = true
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	s.transport = server.Client().Transport
	p, e := s.SavePool(context.Background(), PoolInput{Pool: Pool{Name: "oss", Kind: OSS, Endpoint: server.URL, Bucket: "uvp-test", Region: "cn-hangzhou", Capacity: 1, Threshold: 90}, AccessKey: "testing", Secret: "dummy"}, true)
	require.NoError(t, e)
	d, e := s.destination(context.Background(), p)
	require.NoError(t, e)
	defer d.close()
	require.NoError(t, d.putOSSParts(context.Background(), "clip.mp4", strings.NewReader("0123456789"), 10, 4))
	require.Error(t, d.putOSSParts(context.Background(), "clip.mp4", strings.NewReader("fail"), 4, 4))
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"0123", "4567", "89"}, parts)
	require.True(t, completed)
	require.True(t, aborted)
}

func TestStorageWorkerDrainsQueue(t *testing.T) {
	s, r, _ := storageFixture(t)
	j := indexFixture(t, s, r, Policy{Name: "本地", LocalDays: 5})
	for i := 1; i < 10; i++ {
		var f models.GbRecordingFile
		require.NoError(t, s.db.First(&f, j.FileID).Error)
		f.ID = 0
		f.FileKey = fmt.Sprintf("queue-%d", i)
		require.NoError(t, s.db.Create(&f).Error)
		require.NoError(t, r.indexStorage(s.db, &f, time.Now()))
	}
	s.Start(s.catalog)
	t.Cleanup(func() { require.NoError(t, s.Stop()) })
	require.Eventually(t, func() bool {
		var count int64
		return s.db.Model(&StorageJob{}).Where("state=?", "complete").Count(&count).Error == nil && count == 10
	}, 10*time.Second, 50*time.Millisecond)
}

func TestStorageJobPagination(t *testing.T) {
	s, _, _ := storageFixture(t)
	ctx := context.Background()
	now := time.Now()
	for id := uint64(1); id <= 24; id++ {
		require.NoError(t, s.db.Create(&StorageJob{FileID: id, State: "failed", Channel: "园区", RemoteID: 5, UpdatedAt: now}).Error)
	}
	for _, tc := range []struct {
		page, size, offset, count int
		first                     uint64
	}{{1, 0, 0, 20, 24}, {2, 10, 0, 10, 14}, {0, 10, 8, 10, 16}, {0, 50, 0, 24, 24}, {0, 500, -3, 20, 24}} {
		rows, total, err := s.Jobs(ctx, StorageJobQuery{Page: tc.page, PageSize: tc.size, Offset: tc.offset, State: "failed", Keyword: "园", Pool: 5, Ack: "0"})
		require.NoError(t, err)
		require.EqualValues(t, 24, total)
		require.Len(t, rows, tc.count)
		require.Equal(t, tc.first, rows[0].FileID)
	}
}
