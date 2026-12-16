package core

import (
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/api/drive/v3"

	"gdrive-bisync/internal/types"
)

func TestApplyChangesRemoteDeletionRetainsMetadataForReconciliation(t *testing.T) {
	remoteFiles := types.DriveFileMap{
		"notes.txt": {ID: "remote-notes", Path: "notes.txt"},
	}
	metadata := map[string]*types.FileMetadata{
		"notes.txt": {RemoteMD5Checksum: "previous-remote-md5", LocalMD5Checksum: "local-md5"},
	}

	applyChanges([]*drive.Change{{FileId: "remote-notes", Removed: true}}, remoteFiles, metadata, "root", nil)

	if remoteFiles["notes.txt"] != nil {
		t.Fatal("expected remote record to be removed")
	}
	if metadata["notes.txt"] == nil {
		t.Fatal("expected metadata proof to remain until local deletion succeeds")
	}
}

const (
	testRemoteModTimeRFC3339 = "2026-01-02T03:04:05Z"
	testRootFolderID         = "root"
)

var testModTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

type applyChangesCase struct {
	name            string
	change          *drive.Change
	remoteFiles     types.DriveFileMap
	metadata        map[string]*types.FileMetadata
	localFile       *types.LocalFile
	path            string
	wantHasMetadata bool
	wantRemoteMD5   string
	wantAction      types.SyncAction
}

func applyChangesThenDetermine(c applyChangesCase) (*types.FileMetadata, types.SyncAction) {
	applyChanges([]*drive.Change{c.change}, c.remoteFiles, c.metadata, testRootFolderID, nil)
	return c.metadata[c.path], DetermineSyncAction(c.path, c.localFile, c.remoteFiles[c.path], c.metadata)
}

func TestApplyChangesThenDetermineSyncAction(t *testing.T) {
	cases := []applyChangesCase{
		{
			name: "new remote file in root downloads and creates no metadata",
			change: &drive.Change{FileId: "new1", File: &drive.File{
				Id: "new1", Name: "a.jpg", Parents: []string{testRootFolderID},
				Md5Checksum: "m1", MimeType: "image/jpeg", ModifiedTime: testRemoteModTimeRFC3339,
			}},
			remoteFiles: types.DriveFileMap{},
			metadata:    map[string]*types.FileMetadata{},
			path:        "a.jpg",
			wantAction:  types.ActionDownloadNew,
		},
		{
			name: "new remote file in known subfolder downloads and creates no metadata",
			change: &drive.Change{FileId: "new2", File: &drive.File{
				Id: "new2", Name: "b.jpg", Parents: []string{"d1"},
				Md5Checksum: "m2", MimeType: "image/jpeg", ModifiedTime: testRemoteModTimeRFC3339,
			}},
			remoteFiles: types.DriveFileMap{
				"dir": {ID: "d1", Path: "dir", IsDirectory: true},
			},
			metadata:   map[string]*types.FileMetadata{},
			path:       filepath.Join("dir", "b.jpg"),
			wantAction: types.ActionDownloadNew,
		},
		{
			name: "remote edit with local unchanged keeps last synced remote md5 and downloads",
			change: &drive.Change{FileId: "f1", File: &drive.File{
				Id: "f1", Name: "n.txt", Parents: []string{testRootFolderID},
				Md5Checksum: "new", MimeType: "text/plain", ModifiedTime: testRemoteModTimeRFC3339,
			}},
			remoteFiles: types.DriveFileMap{
				"n.txt": {ID: "f1", Path: "n.txt", MD5Checksum: "old"},
			},
			metadata: map[string]*types.FileMetadata{
				"n.txt": {RemoteMD5Checksum: "old", LocalMD5Checksum: "loc"},
			},
			localFile:       &types.LocalFile{Path: "n.txt", MD5Checksum: "loc", ModTime: testModTime},
			path:            "n.txt",
			wantHasMetadata: true,
			wantRemoteMD5:   "old",
			wantAction:      types.ActionDownloadUpdate,
		},
		{
			name: "remote edit with local also changed falls back to time and reports conflict",
			change: &drive.Change{FileId: "f1", File: &drive.File{
				Id: "f1", Name: "n.txt", Parents: []string{testRootFolderID},
				Md5Checksum: "new", MimeType: "text/plain", ModifiedTime: testRemoteModTimeRFC3339,
			}},
			remoteFiles: types.DriveFileMap{
				"n.txt": {ID: "f1", Path: "n.txt", MD5Checksum: "old"},
			},
			metadata: map[string]*types.FileMetadata{
				"n.txt": {RemoteMD5Checksum: "old", LocalMD5Checksum: "loc"},
			},
			localFile:       &types.LocalFile{Path: "n.txt", MD5Checksum: "loc2", ModTime: testModTime},
			path:            "n.txt",
			wantHasMetadata: true,
			wantRemoteMD5:   "old",
			wantAction:      types.ActionUploadConflict,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotMetadata, gotAction := applyChangesThenDetermine(tc)

			if tc.wantHasMetadata != (gotMetadata != nil) {
				t.Fatalf("metadata present = %v, want %v", gotMetadata != nil, tc.wantHasMetadata)
			}
			if gotMetadata != nil && gotMetadata.RemoteMD5Checksum != tc.wantRemoteMD5 {
				t.Fatalf("RemoteMD5Checksum = %q, want %q", gotMetadata.RemoteMD5Checksum, tc.wantRemoteMD5)
			}
			if gotAction != tc.wantAction {
				t.Fatalf("action = %v, want %v", gotAction, tc.wantAction)
			}
		})
	}
}
