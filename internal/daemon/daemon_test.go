package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/types"
)

const testTimeout = 10 * time.Second

// slowDrive holds one file whose download only ends when the sync is stopped.
type slowDrive struct {
	api.DriveClient
	files       types.DriveFileMap
	downloading chan struct{}
}

func (*slowDrive) GetStartPageToken(context.Context) (string, error) { return "token", nil }

func (*slowDrive) FetchChanges(context.Context, api.FetchChangesRequest) (*api.FetchChangesResult, error) {
	return &api.FetchChangesResult{NewPageToken: "token"}, nil
}

func (drive *slowDrive) ListFilesRecursive(context.Context, api.ListFilesRequest) (types.DriveFileMap, error) {
	return drive.files, nil
}

func (drive *slowDrive) DownloadFile(ctx context.Context, _ api.DownloadFileRequest) error {
	close(drive.downloading)
	<-ctx.Done()
	return ctx.Err()
}

func testTarget(t *testing.T) Target {
	t.Helper()
	cfg, err := config.NewForFolders(t.TempDir(), "folder-id")
	if err != nil {
		t.Fatal(err)
	}
	cfg.DesktopNotifications = false
	return Target{Name: "Test", Runtime: appstate.PathsIn(t.TempDir()), Config: cfg}
}

func startDaemon(target Target, drive api.DriveClient) <-chan error {
	ended := make(chan error, 1)
	connect := func(context.Context, string) (api.DriveClient, error) { return drive, nil }
	go func() { ended <- runWith(context.Background(), target, Options{}, connect) }()
	return ended
}

func waitForState(t *testing.T, paths appstate.Paths, want string) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for time.Now().Before(deadline) {
		if status, err := appstate.ReadStatus(paths.StatusFile); err == nil && status.State == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("state never became %q", want)
}

func waitForEnd(t *testing.T, ended <-chan error) error {
	t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(testTimeout):
		t.Fatal("the sync did not stop")
		return nil
	}
}

func TestStopRequestEndsASyncInTheMiddle(t *testing.T) {
	target := testTarget(t)
	drive := &slowDrive{
		files:       types.DriveFileMap{"big.bin": {ID: "big", Name: "big.bin", Path: "big.bin", MD5Checksum: "md5"}},
		downloading: make(chan struct{}),
	}
	ended := startDaemon(target, drive)
	select {
	case <-drive.downloading:
	case <-time.After(testTimeout):
		t.Fatal("the download never started")
	}

	if err := appstate.Request(target.Runtime.StopFile); err != nil {
		t.Fatal(err)
	}
	if err := waitForEnd(t, ended); err != nil {
		t.Fatalf("a requested stop is not an error, got %v", err)
	}
	waitForState(t, target.Runtime, appstate.StateStopped)
	if _, err := os.Stat(filepath.Join(target.Config.LocalSyncPath, "big.bin")); !os.IsNotExist(err) {
		t.Fatal("a stopped download must not leave a file")
	}
	if appstate.IsLocked(target.Runtime.LockFile) {
		t.Fatal("the lock is still held")
	}
}

func TestRestartRequestIsReported(t *testing.T) {
	target := testTarget(t)
	ended := startDaemon(target, &slowDrive{files: types.DriveFileMap{}})
	waitForState(t, target.Runtime, appstate.StateIdle)
	if err := appstate.Request(target.Runtime.RestartFile); err != nil {
		t.Fatal(err)
	}
	if err := waitForEnd(t, ended); !errors.Is(err, ErrRestart) {
		t.Fatalf("expected a restart, got %v", err)
	}
}

func TestMissingSignInNeedsTheUserAndIsShown(t *testing.T) {
	target := testTarget(t)
	target.TokenFile = filepath.Join(t.TempDir(), "missing.json")
	if err := Run(context.Background(), target, Options{}); !errors.Is(err, ErrNeedsUser) {
		t.Fatalf("expected a setup problem, got %v", err)
	}
	status, err := appstate.ReadStatus(target.Runtime.StatusFile)
	if err != nil || status.State != appstate.StateError || status.LastError == "" {
		t.Fatalf("the problem must be visible, got %+v (%v)", status, err)
	}
}

func TestPreviewCountsWithoutChangingFiles(t *testing.T) {
	target := testTarget(t)
	root := target.Config.LocalSyncPath
	if err := os.WriteFile(filepath.Join(root, "local.txt"), []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	drive := &slowDrive{files: types.DriveFileMap{"remote.txt": {ID: "remote", Name: "remote.txt", Path: "remote.txt", MD5Checksum: "md5"}}}
	plan, err := previewFirstSync(context.Background(), drive, target.Config)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Plan{Uploads: 1, Downloads: 1}); plan != want {
		t.Fatalf("plan = %+v, want %+v", plan, want)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatalf("the preview changed the folder: %v", entries)
	}
}
