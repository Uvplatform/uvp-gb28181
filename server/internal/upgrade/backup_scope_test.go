package upgrade

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBackupScopeMixedSizesAndWorkerFailure(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	layout := RegisteredLayout{Root: root, State: filepath.Join(root, "updater-state")}
	data := filepath.Join(root, "data")
	require.NoError(t, os.Mkdir(data, 0700))
	names := make(map[string][]byte)
	for i, size := range []int{0, 1, 9, 64 << 10, 17, 65537, 515, 0, 23, 500000, 7, 19} {
		name := fmt.Sprintf("%02d.bin", i)
		names[name] = bytes.Repeat([]byte{byte(i)}, size)
		require.NoError(t, os.WriteFile(filepath.Join(data, name), names[name], 0600))
	}
	expected, err := standaloneBackupFiles(ctx, layout, "", "", nil)
	require.NoError(t, err)
	require.EqualValues(t, len(names), expected.files)
	dest := filepath.Join(t.TempDir(), "snapshot")
	require.NoError(t, os.MkdirAll(filepath.Join(dest, "data"), 0700))
	existing := filepath.Join(dest, "data", "04.bin")
	require.NoError(t, os.WriteFile(existing, []byte("keep"), 0600))
	_, err = standaloneBackupFiles(ctx, layout, "", dest, &backupMeter{})
	require.ErrorIs(t, err, os.ErrExist)
	body, err := os.ReadFile(existing)
	require.NoError(t, err)
	require.Equal(t, "keep", string(body))

	// Once the function returns all file handles and progress writers are done.
	require.NoError(t, os.Rename(dest, dest+"-failed"))
	meter := &backupMeter{}
	actual, err := standaloneBackupFiles(ctx, layout, "", dest, meter)
	require.NoError(t, err)
	require.Equal(t, expected, actual)
	require.Equal(t, expected.files, meter.report.Data.Files)
	require.Equal(t, expected.bytes, meter.report.Data.Bytes)
	for name, want := range names {
		got, err := os.ReadFile(filepath.Join(dest, "data", name))
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestBackupScopeFailureAndCancelNeverPublishCompletion(t *testing.T) {
	root := t.TempDir()
	layout := RegisteredLayout{Root: root, State: filepath.Join(root, "updater-state")}
	require.NoError(t, os.Mkdir(filepath.Join(root, "config"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "config", "real.yml"), []byte("abc"), 0600))
	rec := TaskRecord{TaskID: strings.Repeat("d", 32), Phase: PhaseBackingUp}
	backup := filepath.Join(layout.State, "backups", rec.TaskID)
	store, err := OpenTaskStore(layout.State)
	require.NoError(t, err)
	defer store.Close()
	ctx := store.backupContext(context.Background())
	for _, failure := range []error{io.ErrShortWrite, context.Canceled} {
		work, cancel := context.WithCancel(ctx)
		err := backupStandalone(work, rec, layout, nil, nil, func(_ string, meter *backupMeter) error {
			require.EqualValues(t, 1, meter.report.Config.Files)
			if failure == context.Canceled {
				cancel()
				return nil
			}
			return failure
		})
		cancel()
		require.ErrorIs(t, err, failure)
		require.NoFileExists(t, filepath.Join(backup, backupCompleteMarker))
		require.Equal(t, "failed", store.backupReport(rec.TaskID).Stage)
	}
	require.NoError(t, backupStandalone(ctx, rec, layout, nil, nil, nil))
	require.FileExists(t, filepath.Join(backup, backupCompleteMarker))
	require.Equal(t, "complete", store.backupReport(rec.TaskID).Stage)
}

func TestBackupScopeKeepsMediaInPlace(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	path := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	write := func(rel string, count int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path(rel)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path(rel), []byte(strings.Repeat("a", count)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "windows" {
		if err := os.Mkdir(path("DATA"), 0700); err != nil {
			t.Fatal(err)
		}
		write("Resource/public/uploads/customer.jpg", 1024)
		write("Resource/public/gb-channel-snapshot/private.jpg", 1024)
		write("Resource/public/index.html", 19)
		write("bin/App.exe", 21)
	}
	for _, rel := range []string{"config/config.yml", "data/secrets/storage.key", "data/redis/appendonly.aof", "data/metadata/zlm-recordings/index", "data/zlm-snapshots-extra/keep"} {
		write(rel, 23)
	}
	names := []string{"data/zlm-recordings/2026/a.mp4", "data/zlm-snapshots/camera/a.jpg"}
	if runtime.GOOS == "windows" {
		names = []string{"data/ZLM-Recordings/2026/a.mp4", "data/ZLM-Snapshots/camera/a.jpg"}
	}
	for _, rel := range names {
		write(rel, 1<<20)
	}
	dbPath := path("data/uvp.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE marker(value TEXT); INSERT INTO marker VALUES ('original');"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	l := RegisteredLayout{Root: root, SQLiteDatabase: dbPath, State: path("updater-state")}
	adapter := newStandaloneAdapter(Registration{Deployment: "standalone", Standalone: l})
	rec := TaskRecord{TaskID: strings.Repeat("c", 32), Phase: PhaseBackingUp, Preflight: &PreflightSnapshot{DatabaseDialect: "sqlite"}}
	plan, err := estimateBackup(ctx, l, "standalone")
	if err != nil {
		t.Fatal(err)
	}
	wantFiles, wantBytes := uint64(5), uint64(115)
	if runtime.GOOS == "windows" {
		wantFiles += 2
		wantBytes += 40
	}
	if plan.files != wantFiles || plan.bytes != wantBytes || plan.sqliteBytes == 0 {
		t.Fatalf("unexpected backup plan %+v", plan)
	}
	write(names[0], 4<<20)
	larger, err := estimateBackup(ctx, l, "standalone")
	if err != nil || larger != plan {
		t.Fatalf("media changed estimate: %v, %v", larger, err)
	}
	write(names[0], 1<<20)
	store, err := OpenTaskStore(l.State)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx = store.backupContext(ctx)
	recordBackupPlan(ctx, rec, plan)
	if err = adapter.Backup(ctx, rec); err != nil {
		t.Fatal(err)
	}
	report := store.backupReport(rec.TaskID)
	if report == nil || report.Stage != "complete" || report.Method != "compact" || report.PlannedFiles != report.Files || report.Files != wantFiles || report.FileBytes != wantBytes || report.DatabaseBytes == 0 {
		t.Fatalf("inconsistent report: %+v", report)
	}
	if report.Config.Bytes != 23 || report.Data.Bytes != 92 || report.Config.Files != 1 || report.Data.Files != 4 || report.Data.PlannedBytes != 92 || report.Program.Bytes != wantBytes-115 || report.Program.PlannedFiles != wantFiles-5 {
		t.Fatalf("unexpected backup groups %+v", report)
	}
	if err = adapter.Backup(ctx, rec); err != nil {
		t.Fatal(err)
	}
	if *store.backupReport(rec.TaskID) != *report {
		t.Fatal("recovery rewrote measurements")
	}
	dest := filepath.Join(l.State, "backups", rec.TaskID)
	for _, rel := range names {
		if info, err := os.Stat(path(rel)); err != nil || info.Size() != 1<<20 {
			t.Errorf("original %s not preserved: %v", rel, err)
		}
		if _, err := os.Stat(filepath.Join(dest, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("unexpected media copy %s: %v", rel, err)
		}
	}
	for _, rel := range []string{"config/config.yml", "data/secrets/storage.key", "data/redis/appendonly.aof", "data/metadata/zlm-recordings/index", "data/zlm-snapshots-extra/keep", "database.sqlite"} {
		if st, err := os.Stat(filepath.Join(dest, rel)); err != nil || st.Size() == 0 {
			t.Errorf("missing %s: %v", rel, err)
		}
	}
	if _, err = os.Stat(filepath.Join(dest, "data", "uvp.db")); !errors.Is(err, os.ErrNotExist) {
		t.Error("database duplicated")
	}
}
