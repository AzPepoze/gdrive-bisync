package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestSharedDriveFollowsItsOwnChanges(t *testing.T) {
	cases := []struct{ name, folder, wantDriveID string }{
		{"folder in a shared drive", `{"driveId": "shared-1"}`, "shared-1"},
		{"folder in My Drive", `{}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var queries []url.Values
			lookups := 0
			service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
				switch {
				case strings.HasSuffix(request.URL.Path, "/files/folder-1"):
					lookups++
					return jsonResponse(request, http.StatusOK, tc.folder), nil
				case strings.HasSuffix(request.URL.Path, "/changes/startPageToken"):
					queries = append(queries, request.URL.Query())
					return jsonResponse(request, http.StatusOK, `{"startPageToken": "1"}`), nil
				default:
					queries = append(queries, request.URL.Query())
					return jsonResponse(request, http.StatusOK, `{"newStartPageToken": "2"}`), nil
				}
			})
			service.FollowFolder("folder-1")
			if _, err := service.GetStartPageToken(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := service.FetchChanges(context.Background(), FetchChangesRequest{PageToken: "1"}); err != nil {
				t.Fatal(err)
			}
			if lookups != 1 || len(queries) != 2 {
				t.Fatalf("lookups = %d, change requests = %d", lookups, len(queries))
			}
			for _, query := range queries {
				if query.Get("driveId") != tc.wantDriveID {
					t.Errorf("driveId = %q, want %q", query.Get("driveId"), tc.wantDriveID)
				}
			}
		})
	}
}
