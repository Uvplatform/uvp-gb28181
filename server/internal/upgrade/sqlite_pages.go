package upgrade

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

// The driver used by the server embeds modernc SQLite but does not expose the
// backup API. Open two independent handles in that same engine. No reflection,
// driver internals, cgo, extra SQLite executable or raw copies of live WALs.
func openBackupHandle(tls *libc.TLS, path string, mode int32) (uintptr, error) {
	name, err := libc.CString(path)
	if err != nil {
		return 0, err
	}
	defer libc.Xfree(tls, name)
	ptr := libc.Xcalloc(tls, 1, strconv.IntSize/8)
	if ptr == 0 {
		return 0, errors.New("sqlite backup handle allocation failed")
	}
	defer libc.Xfree(tls, ptr)
	rc := sqlite.Xsqlite3_open_v2(tls, name, ptr, mode|sqlite.SQLITE_OPEN_PRIVATECACHE|sqlite.SQLITE_OPEN_FULLMUTEX, 0)
	db := libc.AtomicLoadPUintptr(ptr)
	if rc != sqlite.SQLITE_OK || db == 0 {
		if db != 0 {
			sqlite.Xsqlite3_close_v2(tls, db)
		}
		return 0, fmt.Errorf("open sqlite backup handle: sqlite code %d", rc)
	}
	return db, nil
}

type sqliteCopyProgress func(method string, written, total uint64)

func sqlitePageBackup(ctx context.Context, source, destination string, pageSize uint64, update sqliteCopyProgress) (err error) {
	tls := libc.NewTLS()
	defer tls.Close()
	mainName, err := libc.CString("main")
	if err != nil {
		return err
	}
	defer libc.Xfree(tls, mainName)
	src, err := openBackupHandle(tls, source, sqlite.SQLITE_OPEN_READONLY)
	if err != nil {
		return err
	}
	defer sqlite.Xsqlite3_close_v2(tls, src)
	dst, err := openBackupHandle(tls, destination, sqlite.SQLITE_OPEN_READWRITE)
	if err != nil {
		return err
	}
	defer func() {
		if rc := sqlite.Xsqlite3_close_v2(tls, dst); rc != sqlite.SQLITE_OK && err == nil {
			err = fmt.Errorf("close sqlite backup: sqlite code %d", rc)
		}
	}()
	b := sqlite.Xsqlite3_backup_init(tls, dst, mainName, src, mainName)
	if b == 0 {
		return fmt.Errorf("begin sqlite backup: sqlite code %d", sqlite.Xsqlite3_errcode(tls, dst))
	}
	// Always finish, including cancellation. A successful finish by itself
	// does not indicate a complete database. Only SQLITE_DONE can do that.
	defer func() {
		if rc := sqlite.Xsqlite3_backup_finish(tls, b); rc != sqlite.SQLITE_OK && err == nil {
			err = fmt.Errorf("finish sqlite backup: sqlite code %d", rc)
		}
	}()
	pages := int32((2 << 20) / pageSize)
	var blocked time.Time
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		rc := sqlite.Xsqlite3_backup_step(tls, b, pages)
		switch rc {
		case sqlite.SQLITE_DONE, sqlite.SQLITE_OK:
			blocked = time.Time{}
			if update != nil {
				total, left := sqlite.Xsqlite3_backup_pagecount(tls, b), sqlite.Xsqlite3_backup_remaining(tls, b)
				if total > 0 && left >= 0 && left <= total {
					update("pages", uint64(total-left)*pageSize, uint64(total)*pageSize)
				}
			}
			if rc == sqlite.SQLITE_DONE {
				return ctx.Err()
			}
		case sqlite.SQLITE_BUSY, sqlite.SQLITE_LOCKED:
			if blocked.IsZero() {
				blocked = time.Now()
			}
			if time.Since(blocked) > 5*time.Second {
				return fmt.Errorf("sqlite backup remained busy: sqlite code %d", rc)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(40 * time.Millisecond):
			}
		default:
			return fmt.Errorf("copy sqlite pages: sqlite code %d", rc)
		}
	}
}

type sqlitePageStats struct {
	pageSize, pages, free, autoVacuum uint64
}

func (s sqlitePageStats) logicalBytes() uint64  { return s.pages * s.pageSize }
func (s sqlitePageStats) reusableBytes() uint64 { return s.free * s.pageSize }

// Keep VACUUM INTO for small databases and sparsely occupied databases.
// Copying every page of a mostly empty file would waste space and time.
func (s sqlitePageStats) usePages() bool {
	return s.logicalBytes() >= 32<<20 && s.free*4 < s.pages
}

func sqliteFileURI(path string) string { return sqliteURI(path, "ro") }

func sqliteURI(path, mode string) string {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" && filepath.VolumeName(path) != "" && path[0] != '/' {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path}
	return u.String() + "?mode=" + mode + "&_pragma=busy_timeout(1500)"
}

func inspectSQLite(ctx context.Context, path string) (sqlitePageStats, error) {
	var result sqlitePageStats
	db, err := sql.Open("sqlite", sqliteFileURI(path))
	if err != nil {
		return result, err
	}
	defer db.Close()
	// One read transaction is enough for all four counters, even if a live
	// preflight overlaps a writer. No table scans, VACUUM or WAL checkpoint.
	err = db.QueryRowContext(ctx, `SELECT page_size, page_count, freelist_count, auto_vacuum
        FROM pragma_page_size, pragma_page_count, pragma_freelist_count, pragma_auto_vacuum`).
		Scan(&result.pageSize, &result.pages, &result.free, &result.autoVacuum)
	if err != nil {
		return result, fmt.Errorf("read sqlite page statistics: %w", err)
	}
	if result.pageSize < 512 || result.pageSize > 65536 || result.pages > 1<<32 || result.free > result.pages || result.autoVacuum > 2 {
		return result, errors.New("invalid sqlite page statistics")
	}
	return result, nil
}

// Reserve a private, new destination before either SQLite implementation
// opens it. Never truncate a complete snapshot or inherit unrelated sidecars.
func reserveSQLiteSnapshot(dest string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(dest + suffix); err == nil {
			return errors.New("sqlite backup sidecar already exists")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}
