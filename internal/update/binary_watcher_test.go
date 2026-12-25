package update

import (
	"os"
	"path/filepath"
	"testing"
)

func writeBinary(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0755); err != nil {
		t.Fatalf("write binary: %v", err)
	}
}

// replaceBinary swaps in a new file the way an update does: a new inode renamed over the old path.
func replaceBinary(t *testing.T, path string, content string) {
	t.Helper()
	temp := path + ".new"
	writeBinary(t, temp, content)
	if err := os.Rename(temp, path); err != nil {
		t.Fatalf("replace binary: %v", err)
	}
}

func newWatcherFor(t *testing.T, content string) (string, *BinaryWatcher) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gdrive-bisync")
	writeBinary(t, path, content)
	watcher, err := NewBinaryWatcher(path)
	if err != nil {
		t.Fatalf("new watcher: %v", err)
	}
	return path, watcher
}

func TestBinaryWatcherUnchangedFileIsNotReplaced(t *testing.T) {
	_, watcher := newWatcherFor(t, "old-binary")
	for range 3 {
		if watcher.Replaced() {
			t.Fatal("unchanged binary reported as replaced")
		}
	}
}

func TestBinaryWatcherReportsReplacementOnceStable(t *testing.T) {
	path, watcher := newWatcherFor(t, "old-binary")
	replaceBinary(t, path, "new-binary-version")

	if watcher.Replaced() {
		t.Fatal("first sighting of a replacement must wait for a second matching call")
	}
	if !watcher.Replaced() {
		t.Fatal("stable replacement was not reported")
	}
}

func TestBinaryWatcherIgnoresFileStillBeingWritten(t *testing.T) {
	path, watcher := newWatcherFor(t, "old-binary")
	replaceBinary(t, path, "new-a")
	if watcher.Replaced() {
		t.Fatal("first sighting reported as replaced")
	}

	for _, partial := range []string{"new-bb", "new-ccc"} {
		writeBinary(t, path, partial)
		if watcher.Replaced() {
			t.Fatalf("file still changing (%q) reported as replaced", partial)
		}
	}
	if !watcher.Replaced() {
		t.Fatal("file that stopped changing was not reported")
	}
}

func TestBinaryWatcherMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := NewBinaryWatcher(missing); err == nil {
		t.Fatal("expected error for missing binary")
	}

	path, watcher := newWatcherFor(t, "old-binary")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if watcher.Replaced() {
		t.Fatal("missing binary reported as replaced")
	}

	replaceBinary(t, path, "new-binary-version")
	if watcher.Replaced() {
		t.Fatal("previous sighting should have been cleared by the failed stat")
	}
	if !watcher.Replaced() {
		t.Fatal("replacement after a missing period was not reported")
	}
}
