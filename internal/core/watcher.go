package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/services/scanner"
	"gdrive-bisync/internal/store"
	"gdrive-bisync/internal/types"
)

func WatchLocalFiles(
	localPath string,
	driveService api.DriveClient,
	sharedState *SharedState,
	cfg *config.Config,
	dbStore *store.Store,
	isStopped func() bool,
	onError func(error),
) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		logger.Error("Failed to create watcher", "error", err)
		reportWatcherError(onError, err)
		return
	}
	defer func() { _ = watcher.Close() }()

	err = watchFolders(watcher, localPath, localPath, cfg.IgnoreRegexps)
	if err != nil {
		logger.Error("Failed to add watch paths", "error", err)
		reportWatcherError(onError, err)
	}

	logger.Info(fmt.Sprintf("Watching for local changes in: %s", localPath))

	debounceTimers := make(map[string]*time.Timer)
	debounceOps := make(map[string]fsnotify.Op)
	var debounceMu sync.Mutex

	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if isStopped != nil && isStopped() {
				continue
			}

			relativePath, err := filepath.Rel(localPath, event.Name)
			if err != nil {
				continue
			}

			ignored := false
			for _, re := range cfg.IgnoreRegexps {
				if re.MatchString(relativePath) {
					ignored = true
					break
				}
			}
			if ignored {
				continue
			}

			if sharedState != nil && sharedState.IsActiveDownload(relativePath) {
				continue
			}

			if event.Op&fsnotify.Create == fsnotify.Create {
				info, err := os.Stat(event.Name)
				if err == nil && info.IsDir() {
					forgetWatches(watcher, event.Name)
					if err := watchFolders(watcher, localPath, event.Name, cfg.IgnoreRegexps); err != nil {
						logger.Warn("Failed to watch new directory", "path", event.Name, "error", err)
					}
					logger.Debug("Added watch for new directory", "path", event.Name)
				}
			}

			debounceMu.Lock()
			if timer, ok := debounceTimers[relativePath]; ok {
				timer.Stop()
			}

			debounceOps[relativePath] |= event.Op
			relPathCopy := relativePath
			mergedEvent := fsnotify.Event{Name: event.Name, Op: debounceOps[relativePath]}

			debounceTimers[relativePath] = time.AfterFunc(time.Duration(cfg.WatchDebounceDelay)*time.Millisecond, func() {
				debounceMu.Lock()
				delete(debounceTimers, relPathCopy)
				delete(debounceOps, relPathCopy)
				debounceMu.Unlock()
				if isStopped != nil && isStopped() {
					return
				}
				if sharedState != nil {
					sharedState.RunMutation(func() {
						handleWatchEvent(mergedEvent, localPath, relPathCopy, driveService, sharedState, cfg, dbStore, onError)
					})
				} else {
					handleWatchEvent(mergedEvent, localPath, relPathCopy, driveService, sharedState, cfg, dbStore, onError)
				}
			})
			debounceMu.Unlock()

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			logger.Error("Watcher error", "error", err)
			reportWatcherError(onError, err)
		}
	}
}

func watchFolders(watcher *fsnotify.Watcher, localRoot, start string, ignoreRegexps []*regexp.Regexp) error {
	return filepath.Walk(start, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if path != localRoot && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !info.IsDir() {
			return nil
		}
		relativePath, err := filepath.Rel(localRoot, path)
		if err != nil {
			return err
		}
		if shouldIgnorePath(relativePath, ignoreRegexps) {
			return filepath.SkipDir
		}
		return watcher.Add(path)
	})
}

// forgetWatches drops watches on a folder that was renamed to dir, because the old watch still reports under the old path.
func forgetWatches(watcher *fsnotify.Watcher, dir string) {
	for _, watched := range watcher.WatchList() {
		if watched == dir || isDescendant(watched, dir) || !pathExists(watched) {
			_ = watcher.Remove(watched)
		}
	}
}

// remoteChangedSince asks Drive for the current content, because the last sync may be a minute old.
func remoteChangedSince(driveService api.DriveClient, remoteFile *types.DriveFile, lastSynced *types.FileMetadata) (bool, error) {
	current, err := driveService.GetFile(context.Background(), remoteFile.ID)
	if errors.Is(err, api.ErrFileGone) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return !hasBaseline(lastSynced) || current.MD5Checksum != lastSynced.RemoteMD5Checksum, nil
}

func handleWatchEvent(
	event fsnotify.Event,
	localRoot string,
	relativePath string,
	driveService api.DriveClient,
	sharedState *SharedState,
	cfg *config.Config,
	dbStore *store.Store,
	onError func(error),
) {
	logger.Info(fmt.Sprintf("Processing change: %s %s", event.Op.String(), relativePath))

	localFilePath := filepath.Join(localRoot, relativePath)

	if event.Op&fsnotify.Write == fsnotify.Write || event.Op&fsnotify.Create == fsnotify.Create {
		info, err := os.Stat(localFilePath)
		if err != nil {
			return
		}
		if info.IsDir() {
			logger.Info("Deferring directory reconciliation to sync cycle", "path", relativePath, "op", event.Op.String())
			return
		}
		if !info.Mode().IsRegular() {
			return
		}
		if info.Size() == 0 {
			logger.Warn("Skipping 0-byte file", "path", relativePath)
			return
		}

		checksum := fileChecksum(localFilePath)
		var remoteFile *types.DriveFile
		var lastSynced *types.FileMetadata
		held := false
		movedCopy := false
		sharedState.ReadRemoteFiles(func(remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
			remoteFile = remoteFiles[relativePath]
			lastSynced = metadata[relativePath]
			held = isHeld(relativePath, nil, remoteFiles)
			movedCopy = remoteFile == nil && isSyncedElsewhere(checksum, localRoot, metadata)
		})
		if held {
			logger.Info("Skipping a path that can't be synced", "path", relativePath)
			return
		}
		if remoteFile != nil && remoteFile.IsDirectory {
			logger.Info("Deferring file/directory replacement to sync cycle", "path", relativePath)
			return
		}
		if movedCopy || matchesSyncedContent(lastSynced, checksum) {
			logger.Info("Content is already on Drive or was moved, leaving it to the sync cycle", "path", relativePath)
			return
		}

		if remoteFile != nil {
			changed, err := remoteChangedSince(driveService, remoteFile, lastSynced)
			if err != nil {
				logger.Error("Failed to check the Drive file before uploading", "path", relativePath, "error", err)
				reportWatcherError(onError, fmt.Errorf("check %s: %w", relativePath, err))
				return
			}
			if changed {
				logger.Info("Drive has a newer version, leaving it to the sync cycle", "path", relativePath)
				return
			}
		}

		logger.Info("Uploading", "path", relativePath)
		parentFolderID, ok := resolveParentFolderIDFromSharedState(relativePath, sharedState, cfg.RemoteFolderID)
		if !ok {
			logger.Info("Deferring upload until sync cycle because remote parent folder is unavailable", "path", relativePath, "parent", filepath.Dir(relativePath))
			return
		}

		request := api.UploadFileRequest{
			LocalPath:  localFilePath,
			RemotePath: relativePath,
			Name:       filepath.Base(relativePath),
			FolderID:   parentFolderID,
		}
		if remoteFile != nil {
			request.FileID = remoteFile.ID
		}

		uploadedFile, uploadedFrom, err := uploadLocalFile(context.Background(), driveService, request)
		if err != nil {
			logger.Error("Upload failed", "path", relativePath, "error", err)
			reportWatcherError(onError, fmt.Errorf("upload %s: %w", relativePath, err))
			return
		}

		sharedState.WriteRemoteFiles(func(remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) string {
			uploadedFile.HasDuplicate = remoteFile != nil && remoteFile.HasDuplicate
			remoteFiles[relativePath] = uploadedFile
			recordUploadedFile(metadata, relativePath, uploadedFrom, uploadedFile.MD5Checksum)
			return ""
		})

		if dbStore != nil {
			var fileMetadata *types.FileMetadata
			sharedState.ReadRemoteFiles(func(_ types.DriveFileMap, metadata map[string]*types.FileMetadata) {
				fileMetadata = metadata[relativePath]
			})
			if err := dbStore.SaveFileState(relativePath, uploadedFile, fileMetadata); err != nil {
				logger.Error("Failed to persist remote file to store", "path", relativePath, "error", err)
				reportWatcherError(onError, fmt.Errorf("persist %s: %w", relativePath, err))
			}
		}

		logger.Info("Uploaded", "path", relativePath)

	} else if event.Op&fsnotify.Remove == fsnotify.Remove || event.Op&fsnotify.Rename == fsnotify.Rename {
		// Deletions and renames are intentionally handled by the sync cycle.
		// This avoids destructive races where a local rename is interpreted as an immediate remote delete.
		logger.Info("Deferring remove/rename reconciliation to sync cycle", "path", relativePath, "op", event.Op.String())
	}
}

func fileChecksum(absolutePath string) string {
	checksum, err := scanner.GetFileMD5(absolutePath)
	if err != nil {
		logger.Warn("Failed to hash file before upload", "error", err)
		return ""
	}
	return checksum
}

// A moved file keeps its content, so the old path is still in metadata and its file is gone.
func isSyncedElsewhere(checksum, localRoot string, metadata map[string]*types.FileMetadata) bool {
	if checksum == "" {
		return false
	}
	for path, lastSynced := range metadata {
		if hasBaseline(lastSynced) && lastSynced.LocalMD5Checksum == checksum && !existsWithinRoot(localRoot, path) {
			return true
		}
	}
	return false
}

func matchesSyncedContent(lastSynced *types.FileMetadata, checksum string) bool {
	return checksum != "" && hasBaseline(lastSynced) && lastSynced.RemoteMD5Checksum == checksum
}

func reportWatcherError(onError func(error), err error) {
	if onError != nil {
		onError(err)
	}
}
