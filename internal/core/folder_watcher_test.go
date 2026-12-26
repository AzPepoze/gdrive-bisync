package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const eventWait = 500 * time.Millisecond

func collectEvents(t *testing.T, watcher folderWatcher, wait time.Duration) map[string]bool {
	t.Helper()
	seen := make(map[string]bool)
	deadline := time.After(wait)
	for {
		select {
		case event := <-watcher.Events():
			seen[event.Name] = true
		case err := <-watcher.Errors():
			t.Fatalf("watcher failed: %v", err)
		case <-deadline:
			return seen
		}
	}
}

func startWatcher(t *testing.T, root string) folderWatcher {
	t.Helper()
	watcher, err := newFolderWatcher(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	return watcher
}

func TestWatchedFolderCanBeRenamedAndReportsItsNewName(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "A/sub/deep/keep.txt", "keep")
	watcher := startWatcher(t, root)

	renamed := filepath.Join(root, "B")
	if err := os.Rename(filepath.Join(root, "A"), renamed); err != nil {
		t.Fatalf("a watched folder must stay renamable: %v", err)
	}
	if err := watcher.FolderAppeared(renamed); err != nil {
		t.Fatal(err)
	}
	collectEvents(t, watcher, eventWait)

	writeTestFile(t, root, "B/sub/new.txt", "new")
	seen := collectEvents(t, watcher, eventWait)
	if !seen[filepath.Join(root, "B", "sub", "new.txt")] {
		t.Fatalf("no event under the new name, got %v", seen)
	}
	for name := range seen {
		if strings.HasPrefix(name, filepath.Join(root, "A")) {
			t.Fatalf("event reported under the old name: %s", name)
		}
	}
}

func TestWatcherClosesWhileEventsAreWaiting(t *testing.T) {
	root := t.TempDir()
	watcher, err := newFolderWatcher(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "unread.txt", "x")
	time.Sleep(50 * time.Millisecond)
	closed := make(chan error, 1)
	go func() { closed <- watcher.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs")
	}
}
