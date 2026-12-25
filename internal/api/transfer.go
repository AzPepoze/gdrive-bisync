package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"

	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

const defaultFileMode os.FileMode = 0644

func (s *DriveService) DownloadFile(ctx context.Context, request DownloadFileRequest) error {
	logger.Debug("Downloading file from Google Drive", "fileId", request.FileID, "destination", request.DestinationPath)

	downloadCtx, guard, stop := newStallGuard(ctx, downloadStallTimeout)
	defer stop()

	httpResponse, err := s.srv.Files.Get(request.FileID).SupportsAllDrives(true).Context(downloadCtx).Download()
	if err != nil {
		return stallCause(downloadCtx, err)
	}
	defer func() { _ = httpResponse.Body.Close() }()

	temporary, err := os.CreateTemp(filepath.Dir(request.DestinationPath), ".gdrive-download-*.partial")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()

	written, err := io.Copy(temporary, guardedReader{source: httpResponse.Body, guard: guard})
	if err != nil {
		_ = temporary.Close()
		return stallCause(downloadCtx, err)
	}
	if err := temporary.Chmod(downloadedFileMode(request.DestinationPath)); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if request.BeforeReplace != nil {
		if err := request.BeforeReplace(); err != nil {
			return err
		}
	}
	if err := replaceFile(temporaryPath, request.DestinationPath); err != nil {
		return err
	}
	logger.Debug("File downloaded successfully", "size", fmt.Sprintf("%.2f KB", float64(written)/1024), "destination", request.DestinationPath)
	return nil
}

// downloadedFileMode keeps the mode of the file being replaced, so scripts stay executable.
func downloadedFileMode(destination string) os.FileMode {
	info, err := os.Stat(destination)
	if err != nil {
		return defaultFileMode
	}
	return info.Mode().Perm()
}

func (s *DriveService) UploadOrUpdateFile(ctx context.Context, request UploadFileRequest) (*types.DriveFile, error) {
	fileHandle, err := os.Open(request.LocalPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = fileHandle.Close() }()

	fileInfo, err := fileHandle.Stat()
	if err != nil {
		return nil, err
	}
	fileSize := fmt.Sprintf("%.2f KB", float64(fileInfo.Size())/1024)

	newFileID := ""
	if request.FileID != "" {
		logger.Debug("Updating file on Google Drive", "name", request.Name, "size", fileSize, "fileId", request.FileID)
	} else {
		logger.Debug("Uploading new file to Google Drive", "name", request.Name, "size", fileSize)
		if newFileID, err = s.reserveFileID(ctx); err != nil {
			return nil, err
		}
	}

	var response *drive.File
	err = s.retry(ctx, fmt.Sprintf("upload %s", request.RemotePath), normalizeRetryConfig(3), func() error {
		if _, seekErr := fileHandle.Seek(0, io.SeekStart); seekErr != nil {
			return seekErr
		}
		uploadCtx, cancel := uploadContext(ctx, fileInfo.Size())
		defer cancel()

		var callErr error
		if request.FileID != "" {
			call := s.srv.Files.Update(request.FileID, &drive.File{}).
				SupportsAllDrives(true).
				Media(fileHandle, googleapi.ChunkTransferTimeout(uploadChunkTimeout)).
				Fields(driveItemFields).
				Context(uploadCtx)
			response, callErr = call.Do()
			return callErr
		}

		call := s.srv.Files.Create(&drive.File{
			Id:      newFileID,
			Name:    request.Name,
			Parents: []string{request.FolderID},
		}).
			SupportsAllDrives(true).
			Media(fileHandle, googleapi.ChunkTransferTimeout(uploadChunkTimeout)).
			Fields(driveItemFields).
			Context(uploadCtx)
		response, callErr = call.Do()
		if hasStatus(callErr, http.StatusConflict) {
			response, callErr = s.getCreated(uploadCtx, newFileID)
		}
		return callErr
	})
	if err != nil {
		return nil, err
	}

	logger.Debug("File operation completed successfully", "name", request.Name, "id", response.Id)
	return BuildDriveFile(request.RemotePath, response), nil
}

// uploadContext limits single-request uploads. Larger files are limited per chunk instead.
func uploadContext(ctx context.Context, size int64) (context.Context, context.CancelFunc) {
	if size >= googleapi.DefaultUploadChunkSize {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, uploadChunkTimeout)
}
