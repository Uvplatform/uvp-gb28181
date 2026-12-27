package upgrade

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStorageInspectionSeparatesWALReusablePagesAndLogs(t *testing.T) {
	root := t.TempDir()
	write := func(rel string, n int) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("s", n)), 0600))
	}
	for rel, n := range map[string]int{
		"logs/APP/backend.log": 41, "logs/backend.log": 11, "logs/backend.log.err": 4, "logs/zlm/log-1.log": 13,
		"vendor/zlm/log/native.log": 17, "logs/zlm.log": 19, "logs/nginx-access.log": 23, "logs/redis.log": 29,
		"logs/updater.log": 31, "updater-state/events.jsonl": 37, "updater-state/backups/old/database.sqlite": 43,
		"updater-state/prepared-backups/old/database.backup": 3, "logs/tray.log": 47, "data/zlm-snapshots/omit.jpg": 4096,
		"data/zlm-recordings/omit.mp4": 8192, "resource/logs/old.log": 7,
	} {
		write(rel, n)
	}
	dbPath := filepath.Join(root, "data", "库 # 1.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA auto_vacuum=INCREMENTAL; PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; CREATE TABLE gb_sip_trace_message(id INTEGER PRIMARY KEY, raw BLOB); WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<256) INSERT INTO gb_sip_trace_message SELECT i,zeroblob(3700) FROM n; DELETE FROM gb_sip_trace_message WHERE id<224")
	require.NoError(t, err)
	layout := RegisteredLayout{Root: root, SQLiteDatabase: dbPath}
	walBefore, err := os.Stat(dbPath + "-wal")
	require.NoError(t, err)
	report, err := InspectStorage(context.Background(), layout)
	require.NoError(t, err)
	require.NotNil(t, report.SQLite)
	require.Positive(t, report.SQLite.Reusable)
	require.Greater(t, report.SQLite.Logical, report.SQLite.Main)
	require.Equal(t, uint64(2), report.SQLite.AutoVacuum)
	require.Equal(t, uint64(walBefore.Size()), report.SQLite.WAL)
	require.False(t, report.SQLite.PageBackup)
	after, err := os.Stat(dbPath + "-wal")
	require.NoError(t, err)
	require.Equal(t, walBefore.Size(), after.Size())
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM gb_sip_trace_message").Scan(&count))
	require.Equal(t, 33, count)
	want := map[string]uint64{"app": 48, "zlm-native": 30, "zlm-console": 19, "backend": 15, "nginx": 23, "redis": 29, "updater": 68, "backups": 46, "other": 47}
	require.Len(t, report.Areas, len(want))
	for name, size := range want {
		require.Equal(t, size, report.Areas[name].Bytes, name)
		require.False(t, report.Areas[name].Partial, name)
	}
}

func TestStorageInspectionMissingDBAndPartialDirectories(t *testing.T) {
	root := t.TempDir()
	l := RegisteredLayout{Root: root, SQLiteDatabase: filepath.Join(root, "absent.db")}
	_, err := InspectStorage(context.Background(), l)
	require.Error(t, err)
	_, err = os.Stat(l.SQLiteDatabase)
	require.ErrorIs(t, err, os.ErrNotExist)
	l.SQLiteDatabase = ""
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Mkdir(filepath.Join(root, "logs"), 0700))
		require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "logs", "app")))
		r, err := InspectStorage(context.Background(), l)
		require.NoError(t, err)
		require.Nil(t, r.SQLite)
		require.True(t, r.Areas["app"].Partial)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = InspectStorage(ctx, l)
	require.ErrorIs(t, err, context.Canceled)
}

func TestStorageScanHonorsEntryBudget(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "backups"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "backups", "database.sqlite"), []byte("x"), 0600))
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer root.Close()
	remaining := 1
	r := StorageInspection{Areas: map[string]StorageArea{}}
	r.scan(context.Background(), root, "backups", "backups", 0, &remaining)
	require.True(t, r.Areas["backups"].Partial)
	require.Zero(t, r.Areas["backups"].Files)
}
