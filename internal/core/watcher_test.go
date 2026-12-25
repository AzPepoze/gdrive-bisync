package core

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/fsnotify/fsnotify"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/types"
)

func TestHandleWatchEvent_WhenPathIsDirectory_DoesNotUpload(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Server"), 0755); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}

	fakeDrive := &fakeDriveService{}
	sharedState := NewSharedState(types.DriveFileMap{}, map[string]*types.FileMetadata{}, "")
	cfg := &config.Config{RemoteFolderID: "root", IgnoreRegexps: []*regexp.Regexp{}}

	handleWatchEvent(
		fsnotify.Event{Name: filepath.Join(root, "Server"), Op: fsnotify.Create},
		root,
		"Server",
		fakeDrive,
		sharedState,
		cfg,
		nil,
		nil,
	)

	if len(fakeDrive.uploadCalls) != 0 {
		t.Fatalf("expected no uploads for directory event, got %#v", fakeDrive.uploadCalls)
	}
}

func TestHandleWatchEvent_WhenParentFolderIsMissing_RemainsDeferred(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "Server/IP.md", "10.0.0.1")

	fakeDrive := &fakeDriveService{}
	sharedState := NewSharedState(types.DriveFileMap{}, map[string]*types.FileMetadata{}, "")
	cfg := &config.Config{RemoteFolderID: "root", IgnoreRegexps: []*regexp.Regexp{}}

	handleWatchEvent(
		fsnotify.Event{Name: filepath.Join(root, "Server", "IP.md"), Op: fsnotify.Create},
		root,
		"Server/IP.md",
		fakeDrive,
		sharedState,
		cfg,
		nil,
		nil,
	)

	if len(fakeDrive.uploadCalls) != 0 {
		t.Fatalf("expected no upload when remote parent folder is missing, got %#v", fakeDrive.uploadCalls)
	}
}

func TestHandleWatchEvent_WhenParentFolderExists_UploadsFile(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "Server/IP.md", "10.0.0.1")

	fakeDrive := &fakeDriveService{}
	sharedState := NewSharedState(types.DriveFileMap{
		"Server": {ID: "remote-server-folder", Path: "Server", Name: "Server", IsDirectory: true},
	}, map[string]*types.FileMetadata{}, "")
	cfg := &config.Config{RemoteFolderID: "root", IgnoreRegexps: []*regexp.Regexp{}}

	handleWatchEvent(
		fsnotify.Event{Name: filepath.Join(root, "Server", "IP.md"), Op: fsnotify.Create},
		root,
		"Server/IP.md",
		fakeDrive,
		sharedState,
		cfg,
		nil,
		nil,
	)

	if len(fakeDrive.uploadCalls) != 1 {
		t.Fatalf("expected one upload when remote parent exists, got %#v", fakeDrive.uploadCalls)
	}

	remoteSnapshot := sharedState.SnapshotRemoteFiles()
	assertRemoteHasPath(t, remoteSnapshot, "Server/IP.md", false)
}

func TestHandleWatchEvent_ExistingDriveFile(t *testing.T) {
	cases := []struct {
		name, driveMD5 string
		wantUploads    int
	}{
		{"unchanged on Drive uploads", "synced", 1},
		{"newer on Drive waits for the sync cycle", "newer", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, "note.txt", "local edit")
			fakeDrive := &fakeDriveService{currentFile: &types.DriveFile{ID: "note", MD5Checksum: tc.driveMD5}}
			sharedState := NewSharedState(
				types.DriveFileMap{"note.txt": {ID: "note", MD5Checksum: "synced"}},
				map[string]*types.FileMetadata{"note.txt": {RemoteMD5Checksum: "synced"}}, "")
			event := fsnotify.Event{Name: filepath.Join(root, "note.txt"), Op: fsnotify.Write}

			handleWatchEvent(event, root, "note.txt", fakeDrive, sharedState, &config.Config{RemoteFolderID: "root"}, nil, nil)

			if len(fakeDrive.uploadCalls) != tc.wantUploads {
				t.Fatalf("uploads = %d, want %d", len(fakeDrive.uploadCalls), tc.wantUploads)
			}
		})
	}
}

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
