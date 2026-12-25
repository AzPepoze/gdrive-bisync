package core

import (
	"testing"

	"gdrive-bisync/internal/store"
	"gdrive-bisync/internal/types"
)

func stateAfterScopeChange(saved store.Scope) *SharedState {
	current := store.Scope{ScanVersion: scanVersion, FolderID: "folder", IgnoreHash: "hash"}
	remoteFiles := types.DriveFileMap{"a.txt": {ID: "a"}}
	metadata := map[string]*types.FileMetadata{"a.txt": {RemoteMD5Checksum: "a"}}
	return NewStateForScope(saved, current, remoteFiles, metadata, "token")
}

func TestNewStateForScope(t *testing.T) {
	cases := []struct {
		name      string
		saved     store.Scope
		wantToken string
		wantFiles int
	}{
		{"same scope keeps everything", store.Scope{ScanVersion: scanVersion, FolderID: "folder", IgnoreHash: "hash"}, "token", 1},
		{"database from an older version scans in full", store.Scope{}, "", 1},
		{"changed ignore list scans in full", store.Scope{ScanVersion: scanVersion, FolderID: "folder", IgnoreHash: "other"}, "", 1},
		{"changed folder starts fresh", store.Scope{ScanVersion: scanVersion, FolderID: "other", IgnoreHash: "hash"}, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := stateAfterScopeChange(tc.saved)
			if state.GetPageToken() != tc.wantToken {
				t.Fatalf("token = %q, want %q", state.GetPageToken(), tc.wantToken)
			}
			state.ReadRemoteFiles(func(remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
				if len(remoteFiles) != tc.wantFiles || len(metadata) != tc.wantFiles {
					t.Fatalf("files = %d, metadata = %d, want %d", len(remoteFiles), len(metadata), tc.wantFiles)
				}
			})
		})
	}
}
