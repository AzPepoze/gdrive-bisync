package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"google.golang.org/api/drive/v3"

	"gdrive-bisync/internal/types"
)

const fileIDBatchSize = 100

// fileIDPool holds IDs reserved on Drive, so a retried create can't make a second file.
type fileIDPool struct {
	mu  sync.Mutex
	ids []string
}

func (s *DriveService) reserveFileID(ctx context.Context) (string, error) {
	s.fileIDs.mu.Lock()
	defer s.fileIDs.mu.Unlock()
	if len(s.fileIDs.ids) == 0 {
		if err := s.refillFileIDs(ctx); err != nil {
			return "", err
		}
	}
	id := s.fileIDs.ids[0]
	s.fileIDs.ids = s.fileIDs.ids[1:]
	return id, nil
}

func (s *DriveService) refillFileIDs(ctx context.Context) error {
	return s.retry(ctx, "reserve file ids", normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		response, err := s.srv.Files.GenerateIds().Count(fileIDBatchSize).Context(requestCtx).Do()
		if err != nil {
			return err
		}
		if len(response.Ids) == 0 {
			return fmt.Errorf("drive returned no file ids")
		}
		s.fileIDs.ids = response.Ids
		return nil
	})
}

// getCreated reads back an item whose create succeeded but whose reply was lost.
func (s *DriveService) getCreated(ctx context.Context, fileID string) (*drive.File, error) {
	return s.srv.Files.Get(fileID).SupportsAllDrives(true).Fields(driveItemFields).Context(ctx).Do()
}

func (s *DriveService) GetFile(ctx context.Context, fileID string) (*types.DriveFile, error) {
	var response *drive.File
	err := s.retry(ctx, "get file "+fileID, normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()

		var callErr error
		response, callErr = s.srv.Files.Get(fileID).SupportsAllDrives(true).Fields(driveItemFields).Context(requestCtx).Do()
		return callErr
	})
	if hasStatus(err, http.StatusNotFound) {
		return nil, ErrFileGone
	}
	if err != nil {
		return nil, err
	}
	if response.Trashed {
		return nil, ErrFileGone
	}
	return BuildDriveFile("", response), nil
}

func (s *DriveService) CreateFolder(ctx context.Context, request CreateFolderRequest) (*types.DriveFile, error) {
	folderID, err := s.reserveFileID(ctx)
	if err != nil {
		return nil, err
	}

	var response *drive.File
	err = s.retry(ctx, "create folder "+request.RemotePath, normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()

		var callErr error
		response, callErr = s.srv.Files.Create(&drive.File{
			Id:       folderID,
			Name:     request.FolderName,
			MimeType: folderMimeType,
			Parents:  []string{request.ParentFolderID},
		}).
			SupportsAllDrives(true).
			Fields(driveItemFields).
			Context(requestCtx).
			Do()
		if hasStatus(callErr, http.StatusConflict) {
			response, callErr = s.getCreated(requestCtx, folderID)
		}
		return callErr
	})
	if err != nil {
		return nil, err
	}

	folder := BuildDriveFile(request.RemotePath, response)
	folder.IsDirectory = true
	return folder, nil
}

// MoveRemoteFile renames an item and changes its parent when the parent differs. The item keeps its Drive ID.
func (s *DriveService) MoveRemoteFile(ctx context.Context, fileID, newName, oldParentID, newParentID string) (*types.DriveFile, error) {
	var response *drive.File
	err := s.retry(ctx, "move remote file "+fileID, normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()

		call := s.srv.Files.Update(fileID, &drive.File{Name: newName}).
			SupportsAllDrives(true).
			Fields(driveItemFields).
			Context(requestCtx)
		if oldParentID != newParentID {
			call = call.AddParents(newParentID).RemoveParents(oldParentID)
		}

		var callErr error
		response, callErr = call.Do()
		return callErr
	})
	if err != nil {
		return nil, err
	}
	return BuildDriveFile("", response), nil
}

// TrashRemoteFile moves a file to the Drive trash. A file that is already gone counts as done.
func (s *DriveService) TrashRemoteFile(ctx context.Context, fileID string) error {
	err := s.setTrashed(ctx, "trash remote file "+fileID, fileID, true)
	if hasStatus(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func (s *DriveService) UntrashRemoteFile(ctx context.Context, fileID string) error {
	return s.setTrashed(ctx, "untrash remote file "+fileID, fileID, false)
}

func (s *DriveService) setTrashed(ctx context.Context, operation string, fileID string, trashed bool) error {
	return s.retry(ctx, operation, normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		_, err := s.srv.Files.Update(fileID, &drive.File{Trashed: trashed, ForceSendFields: []string{"Trashed"}}).
			SupportsAllDrives(true).
			Context(requestCtx).
			Do()
		return err
	})
}
