//go:build windows

package core

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/windows"
)

// blockRename makes renaming relativePath fail until the returned release function
// is called. Windows refuses to rename or delete an item while a handle is open on
// it that does not share FILE_SHARE_DELETE, so the item itself is held open. Windows
// has no read-only directories that stop a move, so destDir is not used here.
func blockRename(t *testing.T, root, relativePath, destDir string) func() {
	t.Helper()
	path := filepath.Join(root, relativePath)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("failed to stat %s: %v", relativePath, err)
	}
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatalf("invalid path %s: %v", path, err)
	}
	attrs := uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if info.IsDir() {
		// Opening a directory handle needs backup semantics.
		attrs = windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	handle, err := windows.CreateFile(
		pathPtr,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		attrs,
		0,
	)
	if err != nil {
		t.Fatalf("failed to hold %s open: %v", relativePath, err)
	}
	var once sync.Once
	release := func() { once.Do(func() { _ = windows.CloseHandle(handle) }) }
	t.Cleanup(release)
	return release
}
