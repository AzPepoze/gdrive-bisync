package core

import (
	"testing"
	"time"

	"gdrive-bisync/internal/types"
)

func TestDetermineSyncAction_WhenLocalMissingAndRemoteUnchanged_DeletesRemote(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "remote-md5",
			LocalMD5Checksum:  "local-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		nil,
		&types.DriveFile{Path: "a.txt", MD5Checksum: "remote-md5", ModifiedTime: now},
		metadata,
	)

	if action != types.ActionDeleteRemote {
		t.Fatalf("expected %v, got %v", types.ActionDeleteRemote, action)
	}
}

func TestDetermineSyncAction_WhenLocalMissingAndRemoteChanged_DownloadsRemote(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "old-remote-md5",
			LocalMD5Checksum:  "local-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		nil,
		&types.DriveFile{Path: "a.txt", MD5Checksum: "new-remote-md5", ModifiedTime: now.Add(time.Second)},
		metadata,
	)

	if action != types.ActionDownloadUpdate {
		t.Fatalf("expected %v, got %v", types.ActionDownloadUpdate, action)
	}
}

func TestDetermineSyncAction_WhenRemoteMissingAndLocalChanged_UploadsNew(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "remote-md5",
			LocalMD5Checksum:  "old-local-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "new-local-md5", ModTime: now.Add(time.Second)},
		nil,
		metadata,
	)

	if action != types.ActionUploadNew {
		t.Fatalf("expected %v, got %v", types.ActionUploadNew, action)
	}
}

func TestDetermineSyncAction_WhenRemoteWasNeverPersisted_UploadsLocalFile(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"new-file.txt": {
			LocalMD5Checksum: "local-md5",
			LocalModTime:     now,
		},
	}

	action := DetermineSyncAction(
		"new-file.txt",
		&types.LocalFile{Path: "new-file.txt", MD5Checksum: "local-md5", ModTime: now},
		nil,
		metadata,
	)

	if action != types.ActionUploadNew {
		t.Fatalf("expected %v, got %v", types.ActionUploadNew, action)
	}
}

func TestDetermineSyncAction_WhenBothChanged_PreservesLocalWinsPolicy(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "old-remote-md5",
			LocalMD5Checksum:  "old-local-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "new-local-md5", ModTime: now.Add(500 * time.Millisecond)},
		&types.DriveFile{Path: "a.txt", MD5Checksum: "new-remote-md5", ModifiedTime: now.Add(250 * time.Millisecond)},
		metadata,
	)

	if action != types.ActionUploadConflict {
		t.Fatalf("expected %v, got %v", types.ActionUploadConflict, action)
	}
}

func TestDetermineSyncAction_WhenRemoteMissingAndLocalEmptyFileRecentlyTouched_SkipsDelete(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "d41d8cd98f00b204e9800998ecf8427e",
			LocalMD5Checksum:  "d41d8cd98f00b204e9800998ecf8427e",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "d41d8cd98f00b204e9800998ecf8427e", ModTime: now.Add(time.Second)},
		nil,
		metadata,
	)

	if action != types.ActionSkipNoChange {
		t.Fatalf("expected %v, got %v", types.ActionSkipNoChange, action)
	}
}

func TestDetermineSyncAction_WhenRemoteMissingAndLocalEmptyFileUnchanged_DeletesLocal(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "d41d8cd98f00b204e9800998ecf8427e",
			LocalMD5Checksum:  "d41d8cd98f00b204e9800998ecf8427e",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "d41d8cd98f00b204e9800998ecf8427e", ModTime: now},
		nil,
		metadata,
	)

	if action != types.ActionDeleteLocal {
		t.Fatalf("expected %v, got %v", types.ActionDeleteLocal, action)
	}
}

func TestDetermineSyncAction_WhenLocalOnlyAndNeverSynced_UploadsNew(t *testing.T) {
	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "local-md5", ModTime: time.Now()},
		nil,
		map[string]*types.FileMetadata{},
	)

	if action != types.ActionUploadNew {
		t.Fatalf("expected %v, got %v", types.ActionUploadNew, action)
	}
}

func TestDetermineSyncAction_WhenRemoteOnlyAndNeverSynced_DownloadsNew(t *testing.T) {
	action := DetermineSyncAction(
		"a.txt",
		nil,
		&types.DriveFile{Path: "a.txt", MD5Checksum: "remote-md5", ModifiedTime: time.Now()},
		map[string]*types.FileMetadata{},
	)

	if action != types.ActionDownloadNew {
		t.Fatalf("expected %v, got %v", types.ActionDownloadNew, action)
	}
}

func TestDetermineSyncAction_WhenLocalOnlyAndLocalUnchanged_DeletesLocal(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "remote-md5",
			LocalMD5Checksum:  "remote-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "remote-md5", ModTime: now},
		nil,
		metadata,
	)

	if action != types.ActionDeleteLocal {
		t.Fatalf("expected %v, got %v", types.ActionDeleteLocal, action)
	}
}

func TestDetermineSyncAction_WhenBothExistAndOnlyLocalChanged_UploadsUpdate(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "remote-md5",
			LocalMD5Checksum:  "old-local-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "new-local-md5", ModTime: now.Add(time.Second)},
		&types.DriveFile{Path: "a.txt", MD5Checksum: "remote-md5", ModifiedTime: now},
		metadata,
	)

	if action != types.ActionUploadUpdate {
		t.Fatalf("expected %v, got %v", types.ActionUploadUpdate, action)
	}
}

func TestDetermineSyncAction_WhenBothExistAndOnlyRemoteChanged_DownloadsUpdate(t *testing.T) {
	now := time.Now()
	metadata := map[string]*types.FileMetadata{
		"a.txt": {
			RemoteMD5Checksum: "old-remote-md5",
			LocalMD5Checksum:  "old-remote-md5",
			LocalModTime:      now,
		},
	}

	action := DetermineSyncAction(
		"a.txt",
		&types.LocalFile{Path: "a.txt", MD5Checksum: "old-remote-md5", ModTime: now},
		&types.DriveFile{Path: "a.txt", MD5Checksum: "new-remote-md5", ModifiedTime: now.Add(time.Second)},
		metadata,
	)

	if action != types.ActionDownloadUpdate {
		t.Fatalf("expected %v, got %v", types.ActionDownloadUpdate, action)
	}
}

func TestDetermineSyncAction_WhenRemoteOnlyAndMetadataLacksLocalProof_DownloadsNew(t *testing.T) {
	metadata := map[string]*types.FileMetadata{
		"a.jpg": {RemoteMD5Checksum: "remote-md5"},
	}

	action := DetermineSyncAction(
		"a.jpg",
		nil,
		&types.DriveFile{Path: "a.jpg", MD5Checksum: "remote-md5", ModifiedTime: time.Now()},
		metadata,
	)

	if action != types.ActionDownloadNew {
		t.Fatalf("expected %v, got %v", types.ActionDownloadNew, action)
	}
}

func TestPruneOrphanMetadata_DropsOnlyPathsMissingOnBothSides(t *testing.T) {
	metadata := map[string]*types.FileMetadata{
		"gone.txt":   {RemoteMD5Checksum: "m", LocalMD5Checksum: "m"},
		"local.txt":  {RemoteMD5Checksum: "m", LocalMD5Checksum: "m"},
		"remote.txt": {RemoteMD5Checksum: "m", LocalMD5Checksum: "m"},
	}
	localFiles := types.LocalFileMap{"local.txt": {Path: "local.txt"}}
	remoteFiles := types.DriveFileMap{"remote.txt": {Path: "remote.txt"}}

	pruneOrphanMetadata(localFiles, remoteFiles, metadata)

	if metadata["gone.txt"] != nil {
		t.Fatal("expected orphan metadata to be dropped")
	}
	if metadata["local.txt"] == nil || metadata["remote.txt"] == nil {
		t.Fatal("expected metadata with one side present to stay")
	}
}
