package upgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
)

// The installer owns only these two top-level data directories for media.
// They stay in place throughout switch and rollback. Never discard a similarly
// named file, a nested directory, Redis persistence or arbitrary customer data.
func persistentMediaDir(rel string) bool {
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	return rel == "zlm-recordings" || rel == "zlm-snapshots"
}

type backupFootprint struct {
	bytes    uint64
	files    uint64
	reserved uint64
}

func (f *backupFootprint) add(other backupFootprint) error {
	if ^uint64(0)-f.reserved < other.reserved {
		return errors.New("backup capacity overflow")
	}
	f.reserved += other.reserved
	f.bytes += other.bytes
	f.files += other.files
	return nil
}

// Use the same traversal for the space check and the actual backup. WalkDir
// calls us before reading a directory, including very large media archives.
func visitBackupTree(ctx context.Context, root, database string, skipMedia bool, visit func(string, string, fs.FileInfo) error) (backupFootprint, error) {
	var scope backupFootprint
	excluded, err := sqliteSidecarExclusions(root, database)
	if err != nil {
		return scope, err
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path == root && errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() && skipMedia && persistentMediaDir(rel) {
			return fs.SkipDir
		}
		key := rel
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, ok := excluded[key]; ok && !d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("backup source contains a symlink: %s", path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entry := backupFootprint{reserved: capacityBlockSize}
		if info.Mode().IsRegular() {
			entry.bytes = uint64(info.Size())
			entry.files = 1
			entry.reserved += allocatedStorage(entry.bytes)
		} else if !info.IsDir() {
			return fmt.Errorf("unsupported backup source: %s", path)
		}
		if err = scope.add(entry); err != nil {
			return err
		}
		if visit != nil {
			return visit(path, rel, info)
		}
		return nil
	})
	return scope, err
}

// An empty destination is a read-only estimate. Individual files are flushed
// once. Flush directory entries bottom-up without reading all files again.
func standaloneBackupFiles(ctx context.Context, layout RegisteredLayout, database, dest string, meter *backupMeter) (backupPlan, error) {
	var total backupPlan
	var dirs []string
	var buf []byte
	for _, name := range []string{"config", "data"} {
		var visit func(string, string, fs.FileInfo) error
		var copies *errgroup.Group
		walkCtx := ctx
		if dest != "" {
			// Bound the number of pending fsync operations for small files. Never
			// read several large data files concurrently or skip durability checks.
			copies, walkCtx = errgroup.WithContext(ctx)
			copies.SetLimit(4)
			var mu sync.Mutex
			var onCopy func(int, bool)
			if meter != nil {
				meter.beginFiles(name)
				onCopy = func(n int, done bool) {
					mu.Lock()
					defer mu.Unlock()
					meter.addFile(n, done)
				}
			}
			visit = func(path, rel string, info fs.FileInfo) error {
				target := filepath.Join(dest, name, rel)
				if info.IsDir() {
					if err := os.MkdirAll(target, 0700); err != nil {
						return err
					}
					dirs = append(dirs, target)
					return nil
				}
				if info.Size() <= 64<<10 {
					copies.Go(func() error {
						if err := walkCtx.Err(); err != nil {
							return err
						}
						small := make([]byte, max(1, info.Size()))
						return backupFile(walkCtx, path, target, info, small, onCopy)
					})
					return nil
				}
				if buf == nil {
					buf = make([]byte, 256<<10)
				}
				return backupFile(walkCtx, path, target, info, buf, onCopy)
			}
		}
		size, err := visitBackupTree(walkCtx, filepath.Join(layout.Root, name), database, name == "data", visit)
		if copies != nil {
			if copyErr := copies.Wait(); copyErr != nil && (err == nil || errors.Is(err, context.Canceled)) {
				err = copyErr
			}
		}
		if err != nil {
			return total, fmt.Errorf("backup %s: %w", name, err)
		}
		if meter != nil {
			meter.endFiles()
		}
		if name == "config" {
			total.config = size
		} else {
			total.data = size
		}
		if err = total.add(size); err != nil {
			return total, err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		if err := syncDirectory(dirs[i]); err != nil {
			return total, err
		}
	}
	return total, nil
}

func backupFile(ctx context.Context, source, target string, info fs.FileInfo, buf []byte, progress func(int, bool)) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	if opened, err := in.Stat(); err != nil || !os.SameFile(info, opened) {
		return errors.New("backup source changed while opening")
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if out != nil {
			_ = out.Close()
		}
	}()
	var written int64
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		n, readErr := in.Read(buf)
		if n > 0 {
			if int64(n) > info.Size()-written {
				return fmt.Errorf("backup source grew while copying: %s", source)
			}
			m, writeErr := out.Write(buf[:n])
			if writeErr != nil {
				return writeErr
			}
			if m != n {
				return io.ErrShortWrite
			}
			written += int64(n)
			if progress != nil {
				progress(n, false)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if written != info.Size() {
		return fmt.Errorf("backup source size changed: %s", source)
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	out = nil
	if progress != nil {
		progress(0, true)
	}
	return nil
}

func sqliteSidecarExclusions(dataRoot, database string) (map[string]struct{}, error) {
	excluded := map[string]struct{}{}
	if database == "" || !isWithin(dataRoot, database) {
		return excluded, nil
	}
	rel, err := filepath.Rel(dataRoot, database)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		excluded[rel+suffix] = struct{}{}
	}
	return excluded, nil
}
