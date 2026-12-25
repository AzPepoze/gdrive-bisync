package core

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/store"
	"gdrive-bisync/internal/types"
)

// scanVersion rises when older versions may have saved an incomplete remote file list.
const scanVersion = 1

func ScopeFor(cfg *config.Config) store.Scope {
	ignoreHash := sha256.Sum256([]byte(strings.Join(cfg.Ignore, "\n")))
	return store.Scope{
		ScanVersion: scanVersion,
		FolderID:    cfg.RemoteFolderID,
		IgnoreHash:  hex.EncodeToString(ignoreHash[:]),
	}
}

// NewStateForScope drops the saved state that does not fit the current settings.
// An empty page token makes the next sync scan Drive in full.
func NewStateForScope(saved, current store.Scope, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata, pageToken string) *SharedState {
	if saved.FolderID != "" && saved.FolderID != current.FolderID {
		logger.Warn("The Drive folder in the config changed. Starting with a fresh sync state.")
		return NewSharedState(make(types.DriveFileMap), make(map[string]*types.FileMetadata), "")
	}
	if saved != current {
		logger.Info("The saved Drive file list may be incomplete. The next sync scans Drive in full.")
		pageToken = ""
	}
	return NewSharedState(remoteFiles, metadata, pageToken)
}
