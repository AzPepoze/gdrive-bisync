//go:build !windows

package scanner

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestScanMarksSpecialItemsAndFollowsFileLinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "target.txt")
	steps := []error{
		os.WriteFile(target, []byte("content"), 0644),
		os.Symlink(target, filepath.Join(root, "file-link")),
		os.Symlink(outside, filepath.Join(root, "folder-link")),
		os.Symlink(filepath.Join(outside, "missing"), filepath.Join(root, "broken-link")),
		syscall.Mkfifo(filepath.Join(root, "pipe"), 0600),
	}
	for _, err := range steps {
		if err != nil {
			t.Fatal(err)
		}
	}

	files, err := GetLocalFilesRecursive(root, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if files["file-link"].Unsyncable || files["file-link"].MD5Checksum == "" {
		t.Fatalf("a link to a file must sync, got %+v", files["file-link"])
	}
	for _, path := range []string{"folder-link", "broken-link", "pipe"} {
		if files[path] == nil || !files[path].Unsyncable {
			t.Errorf("%s must be listed as unsyncable, got %+v", path, files[path])
		}
	}
}
