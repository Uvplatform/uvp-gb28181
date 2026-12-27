package upgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const capacityReserve uint64 = 256 << 20

// 64 KiB covers supported local Linux filesystem allocation units. Refuse
// larger units rather than silently underestimating many small files.
const capacityBlockSize uint64 = 64 << 10

type filesystemCapacity struct {
	Device    uint64
	Available uint64
	BlockSize uint64
}
type spaceRequirement struct {
	Path  string
	Bytes uint64
}

// RegisteredCapacityPreflight validates the complete archive and budgets space
// on each affected filesystem before the workflow closes the business gate.
// Existing releases are never counted as reclaimable space.
func RegisteredCapacityPreflight(layout RegisteredLayout, deployment string, runner CommandRunner, registeredBackup ...*ExternalBackupRegistration) func(context.Context, TaskRecord) error {
	return func(ctx context.Context, task TaskRecord) error {
		if err := layout.validate(); err != nil {
			return err
		}
		expanded, err := inspectPackage(ctx, task.StagingPath)
		if err != nil {
			return fmt.Errorf("package preflight: %w", err)
		}
		plan, err := estimateBackup(ctx, layout, deployment)
		if err != nil {
			return err
		}
		backup := plan.reserved
		if len(registeredBackup) > 1 {
			return errors.New("multiple external backup registrations")
		}
		if len(registeredBackup) == 1 && registeredBackup[0] != nil {
			registration := registeredBackup[0]
			if err := validateExternalBackupRegistration(registration); err != nil {
				return err
			}
			if registration.MaxBackupBytes == 0 || registration.MaxBackupBytes > ^uint64(0)-backup-capacityReserve {
				return errors.New("external database backup has no bounded capacity evidence")
			}
			backup += registration.MaxBackupBytes
		}
		// Migration extraction and activation extraction can coexist. Round each
		// archive member to filesystem blocks and reserve metadata/headroom too.
		required := []spaceRequirement{
			{layout.State, expanded + backup + capacityReserve},
			{layout.Releases, 2*expanded + capacityReserve},
		}
		if deployment == "compose" {
			output, ok := runner.(CommandOutputRunner)
			if !ok {
				return errors.New("cannot probe Docker storage")
			}
			data, err := output.Output(ctx, "docker", "info", "--format", "{{.DockerRootDir}}")
			if err != nil {
				return fmt.Errorf("probe Docker storage: %w", err)
			}
			root := strings.TrimSpace(string(data))
			if !filepath.IsAbs(root) {
				return errors.New("storage root for Docker must be an absolute local path")
			}
			// Saved layers, imported layers and writable layer need separate room.
			required = append(required, spaceRequirement{root, 3*expanded + capacityReserve})
		}
		if err = checkCapacity(required, probeFilesystemCapacity); err != nil {
			return err
		}
		if deployment == "standalone" || deployment == "systemd" {
			recordBackupPlan(ctx, task, plan)
		}
		return nil
	}
}

func checkCapacity(required []spaceRequirement, probe func(string) (filesystemCapacity, error)) error {
	type budget struct {
		available, required uint64
		path                string
	}
	budgets := map[uint64]budget{}
	for _, r := range required {
		capacity, err := probe(r.Path)
		if err != nil {
			return fmt.Errorf("probe free space for %s: %w", r.Path, err)
		}
		if capacity.BlockSize > capacityBlockSize {
			return fmt.Errorf("filesystem allocation unit at %s exceeds the supported capacity budget", r.Path)
		}
		b, exists := budgets[capacity.Device]
		if !exists {
			b = budget{available: capacity.Available, path: r.Path}
		} else if capacity.Available < b.available {
			b.available = capacity.Available
		}
		if ^uint64(0)-b.required < r.Bytes {
			return errors.New("capacity requirement overflow")
		}
		b.required += r.Bytes
		budgets[capacity.Device] = b
	}
	for _, b := range budgets {
		if b.required > b.available {
			return fmt.Errorf("insufficient disk space at %s: need %d bytes, available %d", b.path, b.required, b.available)
		}
	}
	return nil
}

type backupPlan struct {
	backupFootprint
	config, data, program backupFootprint
	sqliteBytes           uint64
}

func estimateBackup(ctx context.Context, layout RegisteredLayout, deployment string) (backupPlan, error) {
	var plan backupPlan
	if deployment == "compose" {
		// Compose files and host volumes have a different layout. Keep the
		// existing conservative directory budget without excluding any media.
		for _, name := range []string{"config", "data"} {
			size, err := visitBackupTree(ctx, filepath.Join(layout.Root, name), layout.SQLiteDatabase, false, nil)
			if err != nil {
				return plan, err
			}
			if err = plan.add(size); err != nil {
				return plan, err
			}
		}
	} else {
		core, err := standaloneBackupFiles(ctx, layout, layout.SQLiteDatabase, "", nil)
		if err != nil {
			return plan, err
		}
		plan = core
		if deployment == "standalone" {
			programs, err := programBackupSize(ctx, layout)
			if err != nil {
				return plan, err
			}
			plan.program = programs
			if err = plan.add(programs); err != nil {
				return plan, err
			}
		}
	}
	// Count the registered DB once, including a custom DB in a media
	// directory. A WAL may contain pages that have not reached the main file.
	if layout.SQLiteDatabase != "" {
		for _, suffix := range []string{"", "-wal"} {
			info, err := os.Lstat(layout.SQLiteDatabase + suffix)
			if suffix != "" && errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return plan, fmt.Errorf("stat registered sqlite database: %w", err)
			}
			if !info.Mode().IsRegular() {
				return plan, errors.New("registered sqlite database or WAL is not a regular file")
			}
			size := uint64(info.Size())
			if err = plan.add(backupFootprint{reserved: allocatedStorage(size)}); err != nil {
				return plan, err
			}
		}
		// Reserve the main file plus WAL conservatively, but never display
		// that sum as the expected snapshot size. WAL frames can be repeats.
		if deployment != "compose" {
			if stats, err := inspectSQLite(ctx, layout.SQLiteDatabase); err == nil {
				plan.sqliteBytes = stats.logicalBytes()
				if !stats.usePages() {
					plan.sqliteBytes -= stats.reusableBytes()
				}
			}
		}
	}
	return plan, ctx.Err()
}

func inspectPackage(ctx context.Context, path string) (uint64, error) {
	archive, err := openPackageArchive(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = archive.Close() }()
	seen := map[string]bool{}
	directories := map[string]bool{}
	var expanded, storage uint64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		entry, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
		name, err := safeArchiveNameWithDirs(entry.Name)
		if err != nil {
			return 0, err
		}
		components := strings.Split(filepath.ToSlash(name), "/")
		if len(name) > 4096 || len(components) > 64 {
			return 0, errors.New("package path exceeds supported length or depth")
		}
		for _, component := range components {
			if len(component) > 255 {
				return 0, errors.New("package path component exceeds filesystem limit")
			}
		}
		if _, exists := seen[name]; exists || len(seen) >= 10000 {
			return 0, errors.New("duplicate path or too many package entries")
		}
		if directories[name] && !entry.Dir {
			return 0, fmt.Errorf("package file %q replaces a parent directory", name)
		}
		for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
			if isDir, exists := seen[parent]; exists && !isDir {
				return 0, fmt.Errorf("package parent %q is a file", parent)
			}
			directories[parent] = true
			if len(directories) > 10000 {
				return 0, errors.New("package contains too many implicit directories")
			}
		}
		seen[name] = entry.Dir
		if entry.Size < 0 || entry.Size > 8<<30 || expanded > 8<<30-uint64(entry.Size) {
			return 0, errors.New("package expanded size exceeds limit")
		}
		expanded += uint64(entry.Size)
		if entry.Dir {
			directories[name] = true
			if len(directories) > 10000 {
				return 0, errors.New("package contains too many directories")
			}
			continue
		}
		storage += allocatedStorage(uint64(entry.Size)) + capacityBlockSize
		n, err := copyContext(ctx, entry.Body, io.Discard)
		if err != nil {
			return 0, err
		}
		if n != entry.Size {
			return 0, io.ErrUnexpectedEOF
		}
	}
	if len(seen) == 0 {
		return 0, errors.New("empty package")
	}
	if err := archive.Close(); err != nil {
		return 0, fmt.Errorf("verify package archive: %w", err)
	}
	return storage + uint64(len(directories))*capacityBlockSize, nil
}

func allocatedStorage(bytes uint64) uint64 {
	return (bytes + capacityBlockSize - 1) / capacityBlockSize * capacityBlockSize
}
