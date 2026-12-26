package api

import (
	"context"
	"fmt"
	"sync"

	"google.golang.org/api/drive/v3"
)

// changeFeed remembers which list of changes to follow. The user's own list leaves out files in a
// shared drive that other people added and this user never opened, so a shared drive has its own list.
type changeFeed struct {
	mu            sync.Mutex
	folderID      string
	resolved      bool
	sharedDriveID string
}

// FollowFolder sets the synced folder. The shared drive is looked up at the first use, when there is a connection.
func (s *DriveService) FollowFolder(folderID string) {
	s.feed.mu.Lock()
	defer s.feed.mu.Unlock()
	s.feed.folderID = folderID
	s.feed.resolved = false
	s.feed.sharedDriveID = ""
}

func (s *DriveService) sharedDriveID(ctx context.Context) (string, error) {
	s.feed.mu.Lock()
	defer s.feed.mu.Unlock()
	if s.feed.resolved || s.feed.folderID == "" {
		return s.feed.sharedDriveID, nil
	}
	err := s.retry(ctx, "find the shared drive", normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		folder, err := s.srv.Files.Get(s.feed.folderID).SupportsAllDrives(true).Fields("driveId").Context(requestCtx).Do()
		if err != nil {
			return err
		}
		s.feed.sharedDriveID = folder.DriveId
		return nil
	})
	s.feed.resolved = err == nil
	return s.feed.sharedDriveID, err
}

func (s *DriveService) GetStartPageToken(ctx context.Context) (string, error) {
	sharedDriveID, err := s.sharedDriveID(ctx)
	if err != nil {
		return "", err
	}
	var response *drive.StartPageToken
	err = s.retry(ctx, "get start page token", normalizeRetryConfig(3), func() error {
		requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()

		var callErr error
		call := s.srv.Changes.GetStartPageToken().SupportsAllDrives(true).Context(requestCtx)
		if sharedDriveID != "" {
			call = call.DriveId(sharedDriveID)
		}
		response, callErr = call.Do()
		return callErr
	})
	if err != nil {
		return "", err
	}

	return response.StartPageToken, nil
}

func (s *DriveService) FetchChanges(ctx context.Context, request FetchChangesRequest) (*FetchChangesResult, error) {
	request = normalizeFetchChangesRequest(request)
	sharedDriveID, err := s.sharedDriveID(ctx)
	if err != nil {
		return nil, err
	}

	result := &FetchChangesResult{
		Changes:      make([]*drive.Change, 0),
		NewPageToken: request.PageToken,
	}

	pageToken := request.PageToken
	for pageToken != "" {
		var response *drive.ChangeList
		operation := fmt.Sprintf("fetch changes for token %s", pageToken)
		err := s.retry(ctx, operation, normalizeRetryConfig(3), func() error {
			requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
			defer cancel()

			call := applySharedDriveOptionsToChangesList(s.srv.Changes.List(pageToken)).
				Fields(driveChangeFieldsSelector()).
				PageSize(request.PageSize).
				Context(requestCtx)
			if sharedDriveID != "" {
				call = call.DriveId(sharedDriveID)
			}

			var callErr error
			response, callErr = call.Do()
			return callErr
		})
		if err != nil {
			return nil, err
		}

		result.Changes = append(result.Changes, response.Changes...)
		if response.NewStartPageToken != "" {
			result.NewPageToken = response.NewStartPageToken
			break
		}

		pageToken = response.NextPageToken
		if pageToken == "" {
			break
		}
		result.NewPageToken = pageToken
	}

	return result, nil
}
