package upgrade

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const MaxUploadSize int64 = 8 << 30

func ValidateInboxDirectory(root string) error {
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) || root == "." {
		return errors.New("upgrade inbox root must be an absolute path")
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("upgrade inbox root must be a real directory")
	}
	return nil
}

func WriteInboxUpload(ctx context.Context, root string, input io.Reader) (string, error) {
	if err := ValidateInboxDirectory(root); err != nil {
		return "", err
	}
	if input == nil {
		return "", errors.New("upgrade upload is required")
	}
	temporary, err := os.CreateTemp(root, ".upload-*")
	if err != nil {
		return "", fmt.Errorf("create upgrade inbox temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	committed := ""
	defer func() {
		_ = temporary.Close()
		if committed == "" {
			_ = os.Remove(temporaryPath)
		}
	}()
	written, err := copyContext(ctx, io.LimitReader(input, MaxUploadSize+1), temporary)
	if err != nil {
		return "", fmt.Errorf("read upgrade upload: %w", err)
	}
	if written > MaxUploadSize {
		return "", fmt.Errorf("upgrade upload exceeds %d bytes", MaxUploadSize)
	}
	if err := temporary.Sync(); err != nil {
		return "", fmt.Errorf("sync upgrade upload: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close upgrade upload: %w", err)
	}
	for attempt := 0; attempt < 3; attempt++ {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", fmt.Errorf("create upgrade inbox token: %w", err)
		}
		token := hex.EncodeToString(raw[:])
		destination := filepath.Join(root, token)
		if _, err := os.Lstat(destination); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err := os.Rename(temporaryPath, destination); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", fmt.Errorf("commit upgrade upload: %w", err)
		}
		committed = destination
		if err := syncDirectory(root); err != nil {
			_ = os.Remove(destination)
			committed = ""
			return "", fmt.Errorf("sync upgrade inbox: %w", err)
		}
		return destination, nil
	}
	return "", errors.New("unable to allocate upgrade inbox token")
}
