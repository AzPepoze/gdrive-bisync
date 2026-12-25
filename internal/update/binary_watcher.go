package update

import (
	"os"
	"time"
)

// ============================
// Types
// ============================

type fingerprint struct {
	info    os.FileInfo
	size    int64
	modTime time.Time
}

type BinaryWatcher struct {
	path     string
	start    fingerprint
	previous *fingerprint
}

// ============================
// Watcher
// ============================

func NewBinaryWatcher(path string) (*BinaryWatcher, error) {
	start, err := statFingerprint(path)
	if err != nil {
		return nil, err
	}
	return &BinaryWatcher{path: path, start: start}, nil
}

// Replaced reports true once the file differs from its start state and stayed the same since the previous call.
func (watcher *BinaryWatcher) Replaced() bool {
	current, err := statFingerprint(watcher.path)
	if err != nil {
		watcher.previous = nil
		return false
	}
	previous := watcher.previous
	watcher.previous = &current

	changed := !current.matches(watcher.start)
	stable := previous != nil && previous.matches(current)
	return changed && stable
}

// ============================
// Helpers
// ============================

func statFingerprint(path string) (fingerprint, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fingerprint{}, err
	}
	return fingerprint{info: info, size: info.Size(), modTime: info.ModTime()}, nil
}

func (f fingerprint) matches(other fingerprint) bool {
	return os.SameFile(f.info, other.info) && f.size == other.size && f.modTime.Equal(other.modTime)
}
