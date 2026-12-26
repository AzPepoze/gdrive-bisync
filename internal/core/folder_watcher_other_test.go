//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/fsnotify/fsnotify"
)

func TestWatchFoldersAddsNestedFoldersAndSkipsIgnored(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"new/deep/deeper", "new/node_modules/pkg"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0755); err != nil {
			t.Fatal(err)
		}
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = watcher.Close() }()

	ignore := []*regexp.Regexp{regexp.MustCompile(`node_modules`)}
	if err := watchFolders(watcher, root, filepath.Join(root, "new"), ignore); err != nil {
		t.Fatal(err)
	}
	if got := len(watcher.WatchList()); got != 3 {
		t.Fatalf("watched folders = %d (%v), want 3", got, watcher.WatchList())
	}
}
