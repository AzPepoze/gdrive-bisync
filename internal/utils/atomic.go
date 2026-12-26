package utils

import (
	"os"
	"path/filepath"
	"time"
)

const (
	replaceAttempts   = 5
	replaceRetryDelay = 20 * time.Millisecond
)

// WriteFileAtomic replaces the file in one step, so a crash never leaves half a file.
func WriteFileAtomic(path string, content []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".write-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()

	if err := fillFile(temporary, content, mode); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return replaceWithRetry(temporaryPath, path)
}

// replaceWithRetry waits out another process that is reading the file, which blocks a replace on Windows.
func replaceWithRetry(source, destination string) error {
	var err error
	for range replaceAttempts {
		if err = os.Rename(source, destination); err == nil {
			return nil
		}
		time.Sleep(replaceRetryDelay)
	}
	return err
}

func fillFile(file *os.File, content []byte, mode os.FileMode) error {
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if _, err := file.Write(content); err != nil {
		return err
	}
	return file.Sync()
}
