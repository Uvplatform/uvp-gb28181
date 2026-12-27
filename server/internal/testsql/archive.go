// Package testsql supplies fixtures for historical GB28181 migration contracts.
package testsql

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The fixture contains SQL and permission manifests from 75c05f644 that
// ecbc72dee removed from the runtime migration directory.
//
//go:embed testdata/archived-gb28181.zip
var archive []byte

var archived, archiveErr = zip.NewReader(bytes.NewReader(archive), int64(len(archive)))

func ReadArchived(name string) ([]byte, error) {
	if archiveErr != nil {
		return nil, archiveErr
	}
	return fs.ReadFile(archived, name)
}

func ArchivedMigrations() ([]string, error) {
	if archiveErr != nil {
		return nil, archiveErr
	}
	entries, err := fs.ReadDir(archived, "migrations")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, nil
}

// ReadFile allows a legacy SQL contract to inspect its archived source while
// preferring workspace files for migrations that are still active.
func ReadFile(path string) ([]byte, error) {
	body, err := os.ReadFile(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return body, err
	}
	_, relative, ok := strings.Cut(filepath.ToSlash(path), "resource/database/gb28181/")
	if !ok {
		return nil, err
	}
	body, archiveErr := ReadArchived(relative)
	if errors.Is(archiveErr, fs.ErrNotExist) {
		return nil, err
	}
	return body, archiveErr
}
