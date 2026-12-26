package api

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"golang.org/x/sync/errgroup"

	"google.golang.org/api/drive/v3"

	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

func (s *DriveService) ListFilesRecursive(ctx context.Context, request ListFilesRequest) (types.DriveFileMap, error) {
	request = normalizeListRequest(request)

	fileMap := make(types.DriveFileMap)
	var mu sync.Mutex

	group, groupCtx := errgroup.WithContext(ctx)
	sem := make(chan struct{}, request.MaxConcurrent)

	var walk func(folderID string, currentPath string) error
	walk = func(folderID string, currentPath string) error {
		if request.OnProgress != nil {
			request.OnProgress(currentPath)
		}

		select {
		case sem <- struct{}{}:
		case <-groupCtx.Done():
			return groupCtx.Err()
		}
		defer func() { <-sem }()

		var childFolders []*types.DriveFile
		err := s.retry(groupCtx, fmt.Sprintf("list folder %s", currentPath), normalizeRetryConfig(request.MaxRetries), func() error {
			childFolders = nil
			requestCtx, guard, stop := newStallGuard(groupCtx, requestTimeout)
			defer stop()
			call := applySharedDriveOptionsToFilesList(s.srv.Files.List()).
				Q(fmt.Sprintf("'%s' in parents and trashed = false", folderID)).
				Fields(driveFileFieldsSelector()).
				PageSize(1000).
				Context(requestCtx)

			return call.Pages(requestCtx, func(response *drive.FileList) error {
				guard.touch()
				for _, file := range response.Files {
					if !IsUsableName(file.Name) {
						logger.Warn("Skipping Drive item with an unusable name", "fileId", file.Id)
						continue
					}
					filePath := filepath.Join(currentPath, file.Name)
					if shouldIgnorePath(filePath, request.IgnoreRegexps) {
						logger.Debug("Ignoring Drive file/folder", "path", filePath)
						continue
					}

					entry := BuildDriveFile(filePath, file)
					if !canStoreName(file.Name) {
						logger.Warn("This computer can't store a file with this name, so it stays only on Drive", "path", filePath)
					}

					mu.Lock()
					fileMap.Merge(filePath, entry)
					mu.Unlock()

					if entry.IsDirectory && !entry.Unsyncable {
						childFolders = append(childFolders, entry)
					}
				}
				return nil
			})
		})
		if err != nil {
			return err
		}

		for _, child := range childFolders {
			child := child
			group.Go(func() error {
				return walk(child.ID, child.Path)
			})
		}

		return nil
	}

	group.Go(func() error {
		return walk(request.FolderID, "")
	})

	if err := group.Wait(); err != nil {
		return nil, err
	}

	return fileMap, nil
}
