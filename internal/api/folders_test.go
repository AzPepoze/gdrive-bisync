package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestFoldersMergesPagesAndSortsByName(t *testing.T) {
	service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
		query := request.URL.Query().Get("q")
		if !strings.Contains(query, "'parent-1' in parents") || !strings.Contains(query, "mimeType = 'application/vnd.google-apps.folder'") {
			return jsonResponse(request, http.StatusBadRequest, `{"error":"unexpected query"}`), nil
		}

		switch request.URL.Query().Get("pageToken") {
		case "":
			return jsonResponse(request, http.StatusOK, `{"files":[{"id":"f-2","name":"beta"},{"id":"f-1","name":"Alpha"}],"nextPageToken":"page-2"}`), nil
		case "page-2":
			return jsonResponse(request, http.StatusOK, `{"files":[{"id":"f-3","name":"Gamma"}]}`), nil
		default:
			return jsonResponse(request, http.StatusBadRequest, `{"error":"unexpected page token"}`), nil
		}
	})

	folders, err := service.Folders(context.Background(), "parent-1")
	if err != nil {
		t.Fatalf("list folders failed: %v", err)
	}

	want := []Folder{{ID: "f-1", Name: "Alpha"}, {ID: "f-2", Name: "beta"}, {ID: "f-3", Name: "Gamma"}}
	if !slices.Equal(folders, want) {
		t.Fatalf("folders = %+v, want %+v", folders, want)
	}
}
