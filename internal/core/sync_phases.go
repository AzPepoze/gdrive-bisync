package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/services/scanner"
	"gdrive-bisync/internal/types"
	"gdrive-bisync/internal/utils"
)

func ensureSyncRoot(cfg *config.Config, create bool) (string, error) {
	resolvedLocalPath := utils.ResolvePath(cfg.LocalSyncPath)
	if resolvedLocalPath == "" || cfg.RemoteFolderID == "" {
		logger.Error("Error: LOCAL_SYNC_PATH and REMOTE_FOLDER_ID must be configured.")
		return "", fmt.Errorf("invalid configuration")
	}

	if create {
		if err := os.MkdirAll(resolvedLocalPath, 0755); err != nil {
			return "", fmt.Errorf("failed to create local sync path: %w", err)
		}
	} else if _, err := os.Stat(resolvedLocalPath); err != nil {
		return "", fmt.Errorf("dry-run requires existing local sync path: %w", err)
	}

	return resolvedLocalPath, nil
}

func scanLocalFiles(resolvedLocalPath string, cfg *config.Config, metadata map[string]*types.FileMetadata) (types.LocalFileMap, error) {
	logger.Info("Scanning local files...")
	localFiles, err := scanner.GetLocalFilesRecursive(resolvedLocalPath, cfg.IgnoreRegexps, metadata, func(path string) {
		logger.UpdateStatus(fmt.Sprintf("Scanning local: %s", path))
	})
	if err != nil {
		return nil, err
	}
	logger.UpdateStatus("")
	logger.Info("Local scan complete.", "files", len(localFiles))
	return localFiles, nil
}

func refreshRemoteState(
	ctx context.Context,
	driveService api.DriveClient,
	remoteFiles types.DriveFileMap,
	cfg *config.Config,
	pageToken *string,
) error {
	if len(remoteFiles) == 0 || *pageToken == "" {
		return scanRemoteFiles(ctx, driveService, remoteFiles, cfg, pageToken)
	}

	logger.Info("Checking for remote changes...", "token", *pageToken)
	result, err := driveService.FetchChanges(ctx, api.FetchChangesRequest{PageToken: *pageToken})
	if err != nil {
		if api.IsPermanentError(err) && !api.IsConnectionError(err) {
			logger.Error("Drive rejected the change token, the next sync does a full scan", "error", err)
			*pageToken = ""
		}
		return fmt.Errorf("fetch remote changes: %w", err)
	}
	if len(result.Changes) == 0 {
		logger.Info("No remote changes found.")
		*pageToken = result.NewPageToken
		return nil
	}

	rootFolderID, err := resolveRootFolderID(ctx, driveService, cfg.RemoteFolderID)
	if err != nil {
		return fmt.Errorf("find the Drive root folder: %w", err)
	}
	logger.Info(fmt.Sprintf("Processing %d remote changes...", len(result.Changes)))
	if applyChanges(result.Changes, remoteFiles, rootFolderID, cfg.IgnoreRegexps) {
		logger.Info("Remote folders changed, scanning Drive in full")
		*pageToken = ""
		return scanRemoteFiles(ctx, driveService, remoteFiles, cfg, pageToken)
	}
	*pageToken = result.NewPageToken
	return nil
}

// scanRemoteFiles replaces the remote file list. The change token is taken before the scan,
// so changes made during the scan are seen by the next sync.
func scanRemoteFiles(ctx context.Context, driveService api.DriveClient, remoteFiles types.DriveFileMap, cfg *config.Config, pageToken *string) error {
	logger.Info("Performing full remote scan...", "concurrency", cfg.MaxConcurrentScans, "retries", cfg.MaxRetries)
	startToken, err := driveService.GetStartPageToken(ctx)
	if err != nil {
		return fmt.Errorf("get the Drive change token: %w", err)
	}
	scanned, err := driveService.ListFilesRecursive(ctx, api.ListFilesRequest{
		FolderID:      cfg.RemoteFolderID,
		IgnoreRegexps: cfg.IgnoreRegexps,
		OnProgress: func(path string) {
			logger.UpdateStatus(fmt.Sprintf("Scanning remote: %s", path))
		},
		MaxConcurrent: cfg.MaxConcurrentScans,
		MaxRetries:    cfg.MaxRetries,
	})
	logger.UpdateStatus("")
	if err != nil {
		return err
	}
	logger.Info("Remote scan complete.", "files", len(scanned))

	clear(remoteFiles)
	for path, file := range scanned {
		remoteFiles[path] = file
	}
	*pageToken = startToken
	return nil
}

func createRemoteFolders(
	ctx context.Context,
	driveService api.DriveClient,
	folders []string,
	remoteFiles types.DriveFileMap,
	metadata map[string]*types.FileMetadata,
	rootFolderID string,
	dryRun bool,
) error {
	var firstErr error
	for _, path := range folders {
		if dryRun {
			logger.Info("[DRY-RUN] CREATE_REMOTE_FOLDER", "path", path)
			continue
		}
		parentFolderID, ok := resolveRemoteParentFolderID(path, remoteFiles, rootFolderID)
		if !ok {
			logger.Warn("Skipping folder creation, parent not found", "folder", path)
			continue
		}
		logger.Info("Creating remote folder", "path", path)
		folder, err := driveService.CreateFolder(ctx, api.CreateFolderRequest{
			ParentFolderID: parentFolderID,
			FolderName:     filepath.Base(path),
			RemotePath:     path,
		})
		if err != nil {
			logger.Error("Failed to create remote folder", "path", path, "error", err)
			if firstErr == nil {
				firstErr = fmt.Errorf("create remote folder %s: %w", path, err)
			}
			if api.IsConnectionError(err) {
				return firstErr
			}
			continue
		}
		remoteFiles[path] = folder
		metadata[path] = &types.FileMetadata{}
	}
	return firstErr
}

func initializeFolderMetadata(localFiles types.LocalFileMap, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
	for path, local := range localFiles {
		if !local.IsDirectory {
			continue
		}

		if remote := remoteFiles[path]; remote != nil && remote.IsDirectory {
			if _, metaExists := metadata[path]; !metaExists {
				metadata[path] = &types.FileMetadata{}
			}
		}
	}
}

func pruneOrphanMetadata(localFiles types.LocalFileMap, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
	for path := range metadata {
		if localFiles[path] == nil && remoteFiles[path] == nil {
			delete(metadata, path)
		}
	}
}

func shouldIgnorePath(path string, ignoreRegexps []*regexp.Regexp) bool {
	for _, re := range ignoreRegexps {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}
