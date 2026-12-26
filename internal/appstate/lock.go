package appstate

import (
	"fmt"
	"os"
	"time"
)

const (
	lockWait       = 3 * time.Second
	lockRetryDelay = 100 * time.Millisecond
)

type InstanceLock struct {
	file *os.File
}

func AcquireInstanceLock(path string) (*InstanceLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}

	locked, err := tryLockFile(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !locked {
		_ = file.Close()
		return nil, fmt.Errorf("another gdrive-bisync process already owns %s", path)
	}

	if err := file.Truncate(0); err != nil {
		_ = file.Close()
		return nil, err
	}
	if _, err := fmt.Fprintf(file, "%d\n", os.Getpid()); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return nil, err
	}
	return &InstanceLock{file: file}, nil
}

func (lock *InstanceLock) Close() error {
	if lock == nil || lock.file == nil {
		return nil
	}
	unlockErr := unlockFile(lock.file)
	closeErr := lock.file.Close()
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

// IsLocked reports whether another process holds the lock.
func IsLocked(path string) bool {
	file, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	locked, err := tryLockFile(file)
	if err != nil {
		return true
	}
	if locked {
		_ = unlockFile(file)
	}
	return !locked
}

// WaitForInstanceLock waits a moment, because a program that only checks the lock holds it briefly.
func WaitForInstanceLock(path string) (*InstanceLock, error) {
	deadline := time.Now().Add(lockWait)
	for {
		lock, err := AcquireInstanceLock(path)
		if err == nil || time.Now().After(deadline) {
			return lock, err
		}
		time.Sleep(lockRetryDelay)
	}
}
