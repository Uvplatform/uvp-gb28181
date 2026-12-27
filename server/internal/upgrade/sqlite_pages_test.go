package upgrade

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func sqliteFixture(t testing.TB, path string, rows int) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	for _, q := range []string{
		"PRAGMA auto_vacuum=INCREMENTAL",
		"PRAGMA journal_mode=WAL",
		"PRAGMA wal_autocheckpoint=0",
		"CREATE TABLE trace (id INTEGER PRIMARY KEY, device INTEGER, payload BLOB)",
		"CREATE INDEX trace_device ON trace(device, id)",
		fmt.Sprintf("WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<%d) INSERT INTO trace SELECT n,n%%500,zeroblob(1760) FROM seq", rows),
	} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestSQLiteSnapshotAdaptiveMethods(t *testing.T) {
	for _, c := range []struct {
		mb, free uint64
		want     bool
	}{{31, 0, false}, {32, 0, true}, {64, 15, true}, {64, 16, false}, {4096, 4000, false}} {
		stats := sqlitePageStats{pageSize: 4096, pages: c.mb * 256, free: c.free * 256}
		if stats.usePages() != c.want {
			t.Errorf("size=%d free=%d", c.mb, c.free)
		}
	}
}

func TestSQLiteSnapshotIncludesWALAndRecoversAfterCancellation(t *testing.T) {
	if testing.Short() {
		t.Skip("requires a large database")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "原始 库.db")
	dst := filepath.Join(dir, "新快照 01.sqlite")
	db := sqliteFixture(t, src, 17920)
	if _, err := db.Exec("INSERT INTO trace VALUES(17921,7,'last WAL row')"); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(src + "-wal"); err != nil || st.Size() < 32<<20 {
		t.Fatalf("expected an active WAL: %v", err)
	}
	ctx := context.Background()
	st, err := inspectSQLite(ctx, src)
	if err != nil || st.autoVacuum != 2 || !st.usePages() {
		t.Fatalf("inspect=%+v error=%v", st, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	defer cancel()
	err = writeSQLiteSnapshot(cancelled, src, dst, func(_ string, n, total uint64) {
		if n > 0 && n < total {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("early stop: %v", err)
	}
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if _, err = os.Stat(dst + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("partial snapshot survived: %s %v", suffix, err)
		}
	}
	var last, total uint64
	err = writeSQLiteSnapshot(ctx, src, dst, func(method string, n, size uint64) {
		if method != "pages" || n < last || n > size {
			t.Errorf("progress %s %d/%d", method, n, size)
		}
		last, total = n, size
	})
	if err != nil || last == 0 || last != total || last != st.logicalBytes() {
		t.Fatalf("progress=%d/%d stats=%+v error=%v", last, total, st, err)
	}
	if err = checkSQLiteIntegrity(ctx, dst); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("DELETE FROM trace WHERE id>100"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	compact := filepath.Join(dir, "compact.sqlite")
	var method string
	var compactEstimate uint64
	st, err = inspectSQLite(ctx, src)
	if err != nil || st.reusableBytes() == 0 {
		t.Fatalf("sparse stats %+v: %v", st, err)
	}
	plan, err := estimateBackup(ctx, RegisteredLayout{Root: dir, SQLiteDatabase: src}, "systemd")
	if err != nil || plan.sqliteBytes != st.logicalBytes()-st.reusableBytes() || plan.reserved < st.logicalBytes() {
		t.Fatalf("estimate %+v for sparse stats %+v: %v", plan, st, err)
	}
	err = writeSQLiteSnapshot(ctx, src, compact, func(m string, _, estimate uint64) { method = m; compactEstimate = estimate })
	if compactEstimate != plan.sqliteBytes {
		t.Errorf("compact estimate changed to %d, expected %d", compactEstimate, plan.sqliteBytes)
	}
	if err != nil || method != "compact" {
		t.Fatalf("sparse method %q: %v", method, err)
	}
	if info, err := os.Stat(compact); err != nil || info.Size() > 2<<20 {
		t.Errorf("did not compact: %v", err)
	}
	if err = SQLiteRestore(ctx, dst, src); err != nil {
		t.Fatal(err)
	}
	restored, err := sql.Open("sqlite", sqliteFileURI(src))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var value string
	if err = restored.QueryRow("SELECT payload FROM trace WHERE id=17921").Scan(&value); err != nil || value != "last WAL row" {
		t.Fatalf("restored value %q: %v", value, err)
	}
}

func TestSQLiteSnapshotWillNotOverwriteOrOpenWrongPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "记录 #100%.db")
	db := sqliteFixture(t, src, 50)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "test copy.db")
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.WriteFile(dst+suffix, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := SQLiteSnapshot(context.Background(), src, dst); err == nil {
			t.Fatalf("overwrote %s", suffix)
		}
		if b, err := os.ReadFile(dst + suffix); err != nil || string(b) != "existing" {
			t.Fatalf("changed %s", suffix)
		}
		if err := os.Remove(dst + suffix); err != nil {
			t.Fatal(err)
		}
	}
	if err := SQLiteBackup(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkSQLiteBackupStrategy(b *testing.B) {
	for _, sparse := range []bool{false, true} {
		dir := b.TempDir()
		src := filepath.Join(dir, "original.db")
		db := sqliteFixture(b, src, 128*512)
		if sparse {
			if _, err := db.Exec("DELETE FROM trace WHERE id>16384"); err != nil {
				b.Fatal(err)
			}
		}
		if err := db.Close(); err != nil {
			b.Fatal(err)
		}
		ctx := context.Background()
		stats, err := inspectSQLite(ctx, src)
		if err != nil {
			b.Fatal(err)
		}
		for _, method := range []string{"pages", "compact"} {
			b.Run(fmt.Sprintf("sparse=%t/%s", sparse, method), func(b *testing.B) {
				var size int64
				for n := 0; n < b.N; n++ {
					dst := filepath.Join(dir, fmt.Sprintf("copy-%d.db", n))
					if err := reserveSQLiteSnapshot(dst); err != nil {
						b.Fatal(err)
					}
					var copyErr error
					if method == "pages" {
						copyErr = sqlitePageBackup(ctx, src, dst, stats.pageSize, nil)
					} else {
						copyErr = sqliteCompactSnapshot(ctx, src, dst)
					}
					if copyErr != nil {
						b.Fatal(copyErr)
					}
					if err := syncFile(dst); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					st, err := os.Stat(dst)
					if err != nil {
						b.Fatal(err)
					}
					size = st.Size()
					if err = checkSQLiteIntegrity(ctx, dst); err != nil {
						b.Fatal(err)
					}
					if err = os.Remove(dst); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
				b.ReportMetric(float64(stats.logicalBytes())/(1<<20), "input-MiB")
				b.ReportMetric(float64(size)/(1<<20), "output-MiB")
			})
		}
	}
}
