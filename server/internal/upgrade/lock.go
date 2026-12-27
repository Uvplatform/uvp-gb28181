package upgrade

import (
	"errors"
	"os"
	"time"
)

var (
	ErrTaskBusy            = errors.New("another upgrade task is active")
	ErrIdempotencyConflict = errors.New("idempotency key belongs to a different request")
	errUpgradeLockBusy     = errors.New("upgrade state lock is busy")
)

type upgradeLock struct{ file *os.File }

func acquireUpgradeLock(path string) (*upgradeLock, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := lockUpgradeFile(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return &upgradeLock{file: file}, nil
}

func acquireUpgradeLockWait(path string) (*upgradeLock, error) {
	// A task write includes a durable index and directory sync. Slow disks
	// routinely exceed 200 ms. Leave headroom inside the 10 s status RPC
	// without reopening the lock file every millisecond for that whole time.
	deadline := time.Now().Add(4 * time.Second)
	for delay := time.Millisecond; ; delay = min(25*time.Millisecond, 2*delay) {
		lock, err := acquireUpgradeLock(path)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, errUpgradeLockBusy) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(delay)
	}
}

func (l *upgradeLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	unlockErr := unlockUpgradeFile(l.file)
	closeErr := l.file.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
