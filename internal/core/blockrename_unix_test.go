//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"testing"
)

// blockRename makes renaming relativePath into destDir fail until the returned
// release function is called. On Unix a read-only destination directory is enough.
// The test is skipped when running as root, because root ignores permissions.
func blockRename(t *testing.T, root, relativePath, destDir string) func() {
	t.Helper()
	skipWhenRoot(t)
	setDirWritable(t, root, destDir, false)
	return func() { setDirWritable(t, root, destDir, true) }
}

func setDirWritable(t *testing.T, root, relativePath string, writable bool) {
	t.Helper()
	mode := os.FileMode(0555)
	if writable {
		mode = 0755
	}
	if err := os.Chmod(filepath.Join(root, relativePath), mode); err != nil {
		t.Fatalf("failed to chmod %s: %v", relativePath, err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, relativePath), 0755) })
}

func skipWhenRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not block root")
	}
}
