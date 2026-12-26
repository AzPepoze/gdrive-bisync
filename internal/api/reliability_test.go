package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"google.golang.org/api/drive/v3"

	"gdrive-bisync/internal/types"
)

func TestBuildDriveFileMarksItemsThatCannotSync(t *testing.T) {
	cases := []struct {
		name, mime     string
		wantUnsyncable bool
		wantDirectory  bool
	}{
		{"a.txt", "text/plain", false, false},
		{"Folder", folderMimeType, false, true},
		{"Plan", "application/vnd.google-apps.document", true, false},
		{"Link", "application/vnd.google-apps.shortcut", true, false},
		{"AC/DC.mp3", "audio/mpeg", true, false},
	}
	for _, tc := range cases {
		file := BuildDriveFile(tc.name, &drive.File{Name: tc.name, MimeType: tc.mime})
		if file.Unsyncable != tc.wantUnsyncable || file.IsDirectory != tc.wantDirectory {
			t.Errorf("%s: unsyncable=%v directory=%v", tc.name, file.Unsyncable, file.IsDirectory)
		}
	}
	for _, name := range []string{"", ".", "..", "../a.txt", "a/../b"} {
		if IsUsableName(name) {
			t.Errorf("name %q must be rejected", name)
		}
	}
}

func TestMergeKeepsNewestDuplicateInAnyOrder(t *testing.T) {
	older := types.DriveFile{ID: "old", ModifiedTime: time.Unix(1, 0)}
	newer := types.DriveFile{ID: "new", ModifiedTime: time.Unix(2, 0)}
	for _, order := range [][]types.DriveFile{{older, newer}, {newer, older}} {
		files := types.DriveFileMap{}
		for _, entry := range order {
			files.Merge("a.txt", &entry)
		}
		if files["a.txt"].ID != "new" || !files["a.txt"].HasDuplicate {
			t.Fatalf("unexpected winner %+v", files["a.txt"])
		}
	}
}

func TestCreateFolderReadsBackWhenTheFirstReplyWasLost(t *testing.T) {
	creates := 0
	service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(request.URL.Path, "/generateIds"):
			return jsonResponse(request, http.StatusOK, `{"ids":["reserved-1"]}`), nil
		case request.Method == http.MethodPost:
			creates++
			body, _ := io.ReadAll(request.Body)
			if !strings.Contains(string(body), `"id":"reserved-1"`) {
				t.Errorf("create must send the reserved id, got %s", body)
			}
			if creates == 1 {
				return nil, errors.New("connection reset")
			}
			return jsonResponse(request, http.StatusConflict, `{"error":{"code":409}}`), nil
		default:
			return jsonResponse(request, http.StatusOK, `{"id":"reserved-1","name":"Work","mimeType":"application/vnd.google-apps.folder"}`), nil
		}
	})
	folder, err := service.CreateFolder(context.Background(), CreateFolderRequest{ParentFolderID: "root", FolderName: "Work", RemotePath: "Work"})
	if err != nil || folder.ID != "reserved-1" || !folder.IsDirectory {
		t.Fatalf("folder = %+v, err = %v", folder, err)
	}
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	cases := []struct {
		name, body   string
		status       int
		wantRequests int
	}{
		{"not allowed", `{"error":{"code":403,"errors":[{"reason":"insufficientFilePermissions"}]}}`, http.StatusForbidden, 1},
		{"rate limit", `{"error":{"code":403,"errors":[{"reason":"userRateLimitExceeded"}]}}`, http.StatusForbidden, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requests := 0
			service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
				requests++
				return jsonResponse(request, tc.status, tc.body), nil
			})
			if err := service.TrashRemoteFile(context.Background(), "file"); err == nil {
				t.Fatal("expected an error")
			}
			if requests != tc.wantRequests {
				t.Fatalf("requests = %d, want %d", requests, tc.wantRequests)
			}
		})
	}
}

type stalledBody struct{ ctx context.Context }

func (body stalledBody) Read([]byte) (int, error) {
	<-body.ctx.Done()
	return 0, body.ctx.Err()
}

func (stalledBody) Close() error { return nil }

func TestDownloadStopsWhenNoDataArrives(t *testing.T) {
	previous := downloadStallTimeout
	downloadStallTimeout = 50 * time.Millisecond
	t.Cleanup(func() { downloadStallTimeout = previous })
	service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: stalledBody{request.Context()}, Request: request}, nil
	})
	err := service.DownloadFile(context.Background(), DownloadFileRequest{FileID: "f", DestinationPath: filepath.Join(t.TempDir(), "a.txt")})
	if !errors.Is(err, ErrTransferStalled) {
		t.Fatalf("expected a stall error, got %v", err)
	}
}

func TestDownloadKeepsFileModeAndHonoursBeforeReplace(t *testing.T) {
	service := newTestDriveService(t, func(request *http.Request) (*http.Response, error) {
		return jsonResponse(request, http.StatusOK, "new content"), nil
	})
	folder := t.TempDir()
	script := filepath.Join(folder, "run.sh")
	if err := os.WriteFile(script, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(folder, "fresh.txt")
	for path, want := range map[string]os.FileMode{script: 0755, fresh: 0644} {
		if err := service.DownloadFile(context.Background(), DownloadFileRequest{FileID: "f", DestinationPath: path}); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		// Windows has no Unix permission bits, so only check the mode elsewhere.
		if runtime.GOOS != "windows" && info.Mode().Perm() != want {
			t.Fatalf("%s mode = %v, want %v", path, info.Mode().Perm(), want)
		}
	}

	refused := errors.New("refused")
	err := service.DownloadFile(context.Background(), DownloadFileRequest{FileID: "f", DestinationPath: script, BeforeReplace: func() error { return refused }})
	if !errors.Is(err, refused) {
		t.Fatalf("expected BeforeReplace to stop the download, got %v", err)
	}
}

func TestSaveTokenIsPrivateEvenForAnExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	if err := os.WriteFile(path, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := saveToken(path, AuthorizedUser{RefreshToken: "secret"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no Unix permission bits, so only check the mode elsewhere.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %v, want -rw-------", info.Mode().Perm())
	}
}
