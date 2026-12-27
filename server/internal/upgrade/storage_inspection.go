package upgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// StorageInspection is a point-in-time diagnosis, not an authorization to
// upgrade. Never treat a partially enumerated directory as empty.
type StorageInspection struct {
	SQLite     *SQLiteStorage
	BackupFree uint64
	Areas      map[string]StorageArea
}

type SQLiteStorage struct {
	Main, WAL, Logical, Reusable, FreeOnDisk uint64
	AutoVacuum                               uint64
	PageBackup                               bool
}

type StorageArea struct {
	Bytes, Files uint64
	Partial      bool
}

// InspectStorage only reads registered DB counters and metadata in known
// locations. It never counts business rows, follows an archive of recordings,
// issues a checkpoint, or opens logs and backup files to read their contents.
func InspectStorage(ctx context.Context, l RegisteredLayout) (StorageInspection, error) {
	r := StorageInspection{Areas: make(map[string]StorageArea)}
	if err := l.validate(); err != nil {
		return r, err
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	dst, err := probeFilesystemCapacity(l.State)
	if err != nil {
		return r, fmt.Errorf("probe backup volume: %w", err)
	}
	r.BackupFree = dst.Available
	if path := l.SQLiteDatabase; path != "" {
		main, err := os.Lstat(path)
		if err != nil {
			return r, fmt.Errorf("stat sqlite database: %w", err)
		}
		if !main.Mode().IsRegular() || main.Size() < 512 {
			return r, errors.New("expected an initialized regular sqlite database")
		}
		// Windows GetDiskFreeSpaceEx requires a directory. The database
		// volume also hosts its WAL and SQLite journal.
		src, err := probeFilesystemCapacity(filepath.Dir(path))
		if err != nil {
			return r, fmt.Errorf("probe sqlite volume: %w", err)
		}
		var walBytes uint64
		if wal, err := os.Lstat(path + "-wal"); err == nil {
			if !wal.Mode().IsRegular() {
				return r, errors.New("expected a regular sqlite WAL")
			}
			walBytes = uint64(wal.Size())
		} else if !errors.Is(err, os.ErrNotExist) {
			return r, fmt.Errorf("stat sqlite WAL: %w", err)
		}
		stats, err := inspectSQLite(ctx, path)
		if err != nil {
			return r, err
		}
		r.SQLite = &SQLiteStorage{
			Main: uint64(main.Size()), WAL: walBytes, Logical: stats.logicalBytes(),
			Reusable: stats.reusableBytes(), FreeOnDisk: src.Available,
			AutoVacuum: stats.autoVacuum, PageBackup: stats.usePages(),
		}
	}
	// Each location has a separate budget so a large set of historical
	// snapshots cannot prevent a diagnosis of the running services.
	for _, target := range []struct{ root, path, group string }{
		{l.Root, "logs", "logs"}, {l.Root, "vendor/zlm/log", "zlm-native"},
		{l.Root, "resource/logs", "app"}, {l.State, "backups", "backups"},
		{l.State, "prepared-backups", "backups"}, {l.State, "events.jsonl", "updater"},
	} {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		root, err := os.OpenRoot(target.root)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				r.markPartial(target.group)
			}
			continue
		}
		remaining := 50000
		r.scan(ctx, root, filepath.FromSlash(target.path), target.group, 0, &remaining)
		_ = root.Close()
	}
	return r, ctx.Err()
}

func (r *StorageInspection) markPartial(group string) {
	area := r.Areas[group]
	area.Partial = true
	r.Areas[group] = area
}

func logGroup(name string) string {
	name = strings.ToLower(name)
	switch {
	case name == "app":
		return "app"
	case name == "zlm":
		return "zlm-native"
	case strings.HasPrefix(name, "zlm."):
		return "zlm-console"
	case strings.HasPrefix(name, "backend."):
		return "backend"
	case strings.HasPrefix(name, "nginx"):
		return "nginx"
	case strings.HasPrefix(name, "redis."):
		return "redis"
	case strings.HasPrefix(name, "updater."):
		return "updater"
	default:
		return "other"
	}
}

func (r *StorageInspection) scan(ctx context.Context, root *os.Root, path, group string, depth int, remaining *int) {
	if ctx.Err() != nil || depth > 24 || *remaining <= 0 {
		r.markPartial(group)
		return
	}
	*remaining--
	info, err := root.Lstat(path)
	if err != nil {
		if depth > 0 || !errors.Is(err, fs.ErrNotExist) {
			r.markPartial(group)
		}
		return
	}
	if info.Mode().IsRegular() {
		a := r.Areas[group]
		a.Bytes += uint64(info.Size())
		a.Files++
		r.Areas[group] = a
		return
	}
	if !info.IsDir() {
		r.markPartial(group)
		return
	}
	dir, err := root.Open(path)
	if err != nil {
		r.markPartial(group)
		return
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(128)
		for _, entry := range entries {
			if ctx.Err() != nil || *remaining <= 0 {
				r.markPartial(group)
				return
			}
			next := group
			if depth == 0 && group == "logs" {
				next = logGroup(entry.Name())
			}
			r.scan(ctx, root, filepath.Join(path, entry.Name()), next, depth+1, remaining)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				r.markPartial(group)
			}
			return
		}
	}
}
