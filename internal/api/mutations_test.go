package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestUntrashRemoteFileSendsTrashedFalse(t *testing.T) {
	var method, path, body string
	service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
		method = request.Method
		path = request.URL.Path
		encoded, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		body = string(encoded)
		return jsonResponse(request, http.StatusOK, `{"id":"file-1"}`), nil
	})

	if err := service.UntrashRemoteFile(context.Background(), "file-1"); err != nil {
		t.Fatalf("untrash failed: %v", err)
	}
	if method != http.MethodPatch || !strings.HasSuffix(path, "/files/file-1") {
		t.Fatalf("unexpected request %s %s", method, path)
	}
	if !strings.Contains(body, `"trashed":false`) {
		t.Fatalf("request body must send trashed:false, got %s", body)
	}
}
