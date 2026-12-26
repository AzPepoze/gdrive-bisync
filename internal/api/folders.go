package api

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/api/drive/v3"
)

// ============================
// Config
// ============================

const (
	rootFolderID     = "root"
	myDriveName      = "My Drive"
	folderListRetry  = 3
	sharedDrivePage  = 100
	folderPageSize   = 1000
	folderListFields = "nextPageToken, files(id, name)"
)

// ============================
// Types
// ============================

type Folder struct {
	ID   string
	Name string
}

// ============================
// Main logic
// ============================

// MyDrive returns the real ID of the root folder.
func (s *DriveService) MyDrive(ctx context.Context) (Folder, error) {
	var file *drive.File
	err := s.retry(ctx, "read My Drive", normalizeRetryConfig(folderListRetry), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()

		var callErr error
		file, callErr = s.srv.Files.Get(rootFolderID).Fields("id").Context(requestCtx).Do()
		return callErr
	})
	if err != nil {
		return Folder{}, err
	}
	return Folder{ID: file.Id, Name: myDriveName}, nil
}

// SharedDrives lists every shared drive the account can see, sorted by name ignoring case.
func (s *DriveService) SharedDrives(ctx context.Context) ([]Folder, error) {
	var folders []Folder
	err := s.retry(ctx, "list shared drives", normalizeRetryConfig(folderListRetry), func() error {
		folders = nil
		requestCtx, guard, stop := newStallGuard(ctx, requestTimeout)
		defer stop()

		call := s.srv.Drives.List().PageSize(sharedDrivePage).Context(requestCtx)
		return call.Pages(requestCtx, func(response *drive.DriveList) error {
			guard.touch()
			for _, sharedDrive := range response.Drives {
				folders = append(folders, Folder{ID: sharedDrive.Id, Name: sharedDrive.Name})
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(folders, compareFolderNames)
	return folders, nil
}

// Folders lists the subfolders of parentID, sorted by name ignoring case.
func (s *DriveService) Folders(ctx context.Context, parentID string) ([]Folder, error) {
	query := fmt.Sprintf("'%s' in parents and mimeType = '%s' and trashed = false", escapeQueryValue(parentID), folderMimeType)

	var folders []Folder
	err := s.retry(ctx, "list folders", normalizeRetryConfig(folderListRetry), func() error {
		folders = nil
		requestCtx, guard, stop := newStallGuard(ctx, requestTimeout)
		defer stop()

		call := applySharedDriveOptionsToFilesList(s.srv.Files.List()).
			Q(query).
			Fields(folderListFields).
			PageSize(folderPageSize).
			Context(requestCtx)
		return call.Pages(requestCtx, func(response *drive.FileList) error {
			guard.touch()
			for _, file := range response.Files {
				folders = append(folders, Folder{ID: file.Id, Name: file.Name})
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(folders, compareFolderNames)
	return folders, nil
}

// ============================
// Helpers
// ============================

// escapeQueryValue escapes a value for a Drive query inside single quotes.
func escapeQueryValue(value string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value)
}

func compareFolderNames(a, b Folder) int {
	return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}
