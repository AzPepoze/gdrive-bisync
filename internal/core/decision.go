package core

import (
	"time"

	"gdrive-bisync/internal/types"
)

const emptyFileMD5 = "d41d8cd98f00b204e9800998ecf8427e"

// emptiedFileSettleTime is how long a file that just became empty is left alone.
// Some editors write files through a temporary 0-byte state.
const emptiedFileSettleTime = time.Minute

// hasBaseline reports whether this path was ever equal on both sides.
// RemoteMD5Checksum is that shared content. The local fields are only a hash cache.
func hasBaseline(lastSyncedInfo *types.FileMetadata) bool {
	return lastSyncedInfo != nil && lastSyncedInfo.RemoteMD5Checksum != ""
}

func hasLocalProof(lastSyncedInfo *types.FileMetadata) bool {
	return lastSyncedInfo.LocalMD5Checksum != "" || !lastSyncedInfo.LocalModTime.IsZero()
}

func localChangedSinceSync(localFile *types.LocalFile, lastSyncedInfo *types.FileMetadata) bool {
	if localFile == nil || lastSyncedInfo == nil {
		return false
	}

	if localFile.MD5Checksum != "" && lastSyncedInfo.RemoteMD5Checksum != "" {
		return localFile.MD5Checksum != lastSyncedInfo.RemoteMD5Checksum
	}

	if !lastSyncedInfo.LocalModTime.IsZero() {
		return !localFile.ModTime.Equal(lastSyncedInfo.LocalModTime)
	}

	return false
}

func remoteChangedSinceSync(remoteFile *types.DriveFile, lastSyncedInfo *types.FileMetadata) bool {
	if remoteFile == nil || lastSyncedInfo == nil {
		return false
	}

	if remoteFile.MD5Checksum != "" && lastSyncedInfo.RemoteMD5Checksum != "" {
		return remoteFile.MD5Checksum != lastSyncedInfo.RemoteMD5Checksum
	}

	return false
}

func likelyTransientEmptyLocalFile(localFile *types.LocalFile, lastSyncedInfo *types.FileMetadata) bool {
	if localFile == nil || lastSyncedInfo == nil {
		return false
	}

	if localFile.MD5Checksum != emptyFileMD5 || lastSyncedInfo.LocalMD5Checksum != emptyFileMD5 {
		return false
	}

	if lastSyncedInfo.LocalModTime.IsZero() {
		return false
	}

	return localFile.ModTime.After(lastSyncedInfo.LocalModTime)
}

func recentlyEmptied(localFile *types.LocalFile, lastSyncedInfo *types.FileMetadata) bool {
	return localFile.MD5Checksum == emptyFileMD5 &&
		lastSyncedInfo.RemoteMD5Checksum != emptyFileMD5 &&
		time.Since(localFile.ModTime) < emptiedFileSettleTime
}

func DetermineSyncAction(
	filePath string,
	localFile *types.LocalFile,
	remoteFile *types.DriveFile,
	metadata map[string]*types.FileMetadata,
) types.SyncAction {
	lastSyncedInfo := metadata[filePath]
	hasSynced := hasBaseline(lastSyncedInfo)

	if hasSynced && localFile != nil && recentlyEmptied(localFile, lastSyncedInfo) {
		return types.ActionSkipNoChange
	}

	// --- Deletion Logic ---
	if hasSynced {
		if localFile != nil && remoteFile == nil {
			if localChangedSinceSync(localFile, lastSyncedInfo) {
				// Local changed while remote disappeared. Protect local changes.
				return types.ActionUploadNew
			}
			if likelyTransientEmptyLocalFile(localFile, lastSyncedInfo) {
				// Some editors create/rename files through temporary 0-byte states.
				// Avoid deleting local content while it is still being settled.
				return types.ActionSkipNoChange
			}
			// File exists locally and was synced before, but now missing remotely and local is unchanged.
			return types.ActionDeleteLocal
		}
		if localFile == nil && remoteFile != nil {
			if !hasLocalProof(lastSyncedInfo) {
				// Without a recorded local copy, metadata cannot prove the file was ever
				// downloaded, so a missing local file is not a local deletion.
				return types.ActionDownloadNew
			}
			if remoteChangedSinceSync(remoteFile, lastSyncedInfo) {
				// Remote changed since last sync. Avoid destructive delete and restore locally.
				return types.ActionDownloadUpdate
			}
			// File exists remotely and was synced before, but now missing locally and remote is unchanged.
			return types.ActionDeleteRemote
		}
	}

	if localFile != nil && remoteFile == nil {
		return types.ActionUploadNew
	}

	if localFile == nil && remoteFile != nil {
		return types.ActionDownloadNew
	}

	if localFile != nil && remoteFile != nil {
		// If MD5 checksums are available and match, files are identical.
		if localFile.MD5Checksum != "" && remoteFile.MD5Checksum != "" && localFile.MD5Checksum == remoteFile.MD5Checksum {
			return types.ActionSkipIdentical
		}

		if hasSynced {
			remoteChanged := remoteChangedSinceSync(remoteFile, lastSyncedInfo)
			localChanged := localChangedSinceSync(localFile, lastSyncedInfo)

			if !remoteChanged {
				if localChanged {
					return types.ActionUploadUpdate
				}
				return types.ActionSkipNoChange
			}

			if !localChanged {
				return types.ActionDownloadUpdate
			}
		}

		// Fallback for first sync or ambiguous metadata: retain local-protect policy.
		buffer := 2 * time.Second
		if remoteFile.ModifiedTime.After(localFile.ModTime.Add(buffer)) {
			return types.ActionDownloadUpdate
		}

		// Local is newer or we can't decide based on time, treat as conflict.
		return types.ActionUploadConflict // Local version wins in this implementation
	}

	return types.ActionSkipNoChange
}
