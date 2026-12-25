package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

// ============================
// Harness
// ============================

func (b *syncBench) driveID(path string) string {
	b.t.Helper()
	id := b.drive.idAt(path)
	if id == "" {
		b.t.Fatalf("drive has no item at %s", path)
	}
	return id
}

func (b *syncBench) rename(oldPath, newPath string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(b.root, newPath)), 0755); err != nil {
		b.t.Fatalf("failed to create parent of %s: %v", newPath, err)
	}
	if err := os.Rename(filepath.Join(b.root, oldPath), filepath.Join(b.root, newPath)); err != nil {
		b.t.Fatalf("failed to rename %s to %s: %v", oldPath, newPath, err)
	}
}

func (b *syncBench) addDriveFolder(name string) string {
	return b.drive.add("root", name, "", folderMime)
}

func (b *syncBench) assertMoves(want ...string) {
	b.t.Helper()
	if len(want) == 0 && len(b.drive.moveCalls) == 0 {
		return
	}
	if !reflect.DeepEqual(b.drive.moveCalls, want) {
		b.t.Fatalf("drive move calls = %v, want %v", b.drive.moveCalls, want)
	}
}

func (b *syncBench) assertDriveCount(want int) {
	b.t.Helper()
	if got := len(b.drive.paths()); got != want {
		b.t.Fatalf("drive has %d items, want %d: %v", got, want, b.drive.paths())
	}
}

func (b *syncBench) syncWith(options SyncOptions) error {
	return Sync(b.drive, b.remote, b.metadata, b.cfg, &b.token, nil, nil, options)
}

// ============================
// File moves
// ============================

func TestMoveFileRenamedLocally(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	id := b.driveID("a.txt")

	b.rename("a.txt", "b.txt")
	b.sync()

	b.assertDrive("b.txt", "hello")
	if got := b.driveID("b.txt"); got != id {
		t.Fatalf("drive ID changed from %s to %s", id, got)
	}
	b.assertNotOnDrive("a.txt")
	b.assertMoves(id)
	b.assertDriveCount(1)
}

func TestMoveFileRenamedOnDrive(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	id := b.driveID("a.txt")

	b.drive.edit(id, func(file *memoryFile) { file.name = "b.txt" })
	b.sync()

	b.assertLocal("b.txt", "hello")
	assertPathMissing(t, b.root, "a.txt")
	if got := b.driveID("b.txt"); got != id {
		t.Fatalf("drive ID changed from %s to %s", id, got)
	}
	b.assertMoves()
	b.assertDriveCount(1)
}

func TestMoveFileIntoFolderLocally(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	id := b.driveID("a.txt")

	b.rename("a.txt", "sub/a.txt")
	b.sync()

	b.assertDrive("sub/a.txt", "hello")
	if got := b.driveID("sub/a.txt"); got != id {
		t.Fatalf("drive ID changed from %s to %s", id, got)
	}
	b.assertNotOnDrive("a.txt")
	b.assertMoves(id)
}

func TestMoveFileIntoFolderOnDrive(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.write("sub/keep.txt", "keep")
	b.sync()
	id := b.driveID("a.txt")

	b.drive.edit(id, func(file *memoryFile) { file.parent = b.driveID("sub") })
	b.sync()

	b.assertLocal("sub/a.txt", "hello")
	assertPathMissing(t, b.root, "a.txt")
	if got := b.driveID("sub/a.txt"); got != id {
		t.Fatalf("drive ID changed from %s to %s", id, got)
	}
	b.assertMoves()
}

func TestDuplicateContentMovesOnlyTheRenamedFileLocally(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "same")
	b.write("b.txt", "same")
	b.sync()
	idA, idB := b.driveID("a.txt"), b.driveID("b.txt")

	b.rename("a.txt", "c.txt")
	b.sync()

	if got := b.driveID("c.txt"); got != idA {
		t.Fatalf("c.txt has drive ID %s, want %s", got, idA)
	}
	if got := b.driveID("b.txt"); got != idB {
		t.Fatalf("b.txt has drive ID %s, want %s", got, idB)
	}
	b.assertMoves(idA)
	b.assertDriveCount(2)
}

func TestDuplicateContentRenamedOnDriveMovesOnlyThatFile(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "same")
	b.write("b.txt", "same")
	b.sync()
	idA := b.driveID("a.txt")

	b.drive.edit(idA, func(file *memoryFile) { file.name = "c.txt" })
	b.sync()

	b.assertLocal("c.txt", "same")
	b.assertLocal("b.txt", "same")
	assertPathMissing(t, b.root, "a.txt")
	b.assertMoves()
	b.assertDriveCount(2)
}

func TestEmptyFileMovesWhenBasenameIsSame(t *testing.T) {
	b := newSyncBench(t)
	b.write("dir1/note.txt", "")
	b.sync()
	id := b.driveID("dir1/note.txt")

	b.rename("dir1/note.txt", "dir2/note.txt")
	b.sync()

	if got := b.driveID("dir2/note.txt"); got != id {
		t.Fatalf("drive ID changed from %s to %s", id, got)
	}
	b.assertMoves(id)
}

func TestEmptyFileWithDifferentNameIsUploadedAsNew(t *testing.T) {
	b := newSyncBench(t)
	b.write("x.txt", "")
	b.sync()
	idX := b.driveID("x.txt")

	b.rename("x.txt", "y.txt")
	b.sync()

	if got := b.driveID("y.txt"); got == idX {
		t.Fatalf("y.txt kept the drive ID of x.txt, want a new upload")
	}
	b.assertNotOnDrive("x.txt")
	b.assertMoves()
}

func TestEmptyFileRenamedOnDrive(t *testing.T) {
	b := newSyncBench(t)
	b.write("e.txt", "")
	b.sync()
	id := b.driveID("e.txt")

	b.drive.edit(id, func(file *memoryFile) { file.name = "f.txt" })
	b.sync()

	b.assertLocal("f.txt", "")
	assertPathMissing(t, b.root, "e.txt")
	b.assertMoves()
}

func TestMovedAndEditedFileIsReuploaded(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")

	b.rename("a.txt", "b.txt")
	b.write("b.txt", "changed")
	b.sync()

	b.assertDrive("b.txt", "changed")
	if got := b.driveID("b.txt"); got == idA {
		t.Fatalf("b.txt kept the drive ID of a.txt, want a re-upload")
	}
	b.assertNotOnDrive("a.txt")
	b.assertMoves()
}

func TestRenamedFileEditedOnDriveKeepsDriveEdit(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	id := b.driveID("a.txt")

	b.rename("a.txt", "b.txt")
	b.drive.edit(id, func(file *memoryFile) { file.content = "from drive" })
	b.sync()

	b.assertLocal("b.txt", "from drive")
	if got := b.driveID("b.txt"); got != id {
		t.Fatalf("drive ID changed from %s to %s", id, got)
	}
	b.assertMoves(id)
}

// ============================
// Folder moves
// ============================

func TestMoveFolderIntoNewParentLocally(t *testing.T) {
	b := newSyncBench(t)
	b.write("Project/a.txt", "one")
	b.write("Project/b.txt", "two")
	b.sync()
	projectID := b.driveID("Project")
	idA := b.driveID("Project/a.txt")

	b.rename("Project", "Code/Project")
	b.sync()

	b.assertDrive("Code/Project/a.txt", "one")
	b.assertDrive("Code/Project/b.txt", "two")
	if got := b.driveID("Code/Project"); got != projectID {
		t.Fatalf("folder drive ID changed from %s to %s", projectID, got)
	}
	if got := b.driveID("Code/Project/a.txt"); got != idA {
		t.Fatalf("child drive ID changed from %s to %s", idA, got)
	}
	b.assertNotOnDrive("Project")
	b.assertMoves(projectID)
}

func TestMoveFolderIntoNewParentOnDrive(t *testing.T) {
	b := newSyncBench(t)
	b.write("Project/a.txt", "one")
	b.sync()
	projectID := b.driveID("Project")
	codeID := b.addDriveFolder("Code")

	b.drive.edit(projectID, func(file *memoryFile) { file.parent = codeID })
	b.sync()

	b.assertLocal("Code/Project/a.txt", "one")
	assertPathMissing(t, b.root, "Project")
	if got := b.driveID("Code/Project"); got != projectID {
		t.Fatalf("folder drive ID changed from %s to %s", projectID, got)
	}
	b.assertMoves()
}

func TestMoveFolderIntoExistingFolderLocally(t *testing.T) {
	b := newSyncBench(t)
	b.write("Code/keep.txt", "keep")
	b.write("Project/a.txt", "one")
	b.sync()
	projectID := b.driveID("Project")

	b.rename("Project", "Code/Project")
	b.sync()

	b.assertDrive("Code/Project/a.txt", "one")
	if got := b.driveID("Code/Project"); got != projectID {
		t.Fatalf("folder drive ID changed from %s to %s", projectID, got)
	}
	b.assertNotOnDrive("Project")
	b.assertMoves(projectID)
}

func TestMoveFolderIntoExistingFolderOnDrive(t *testing.T) {
	b := newSyncBench(t)
	b.write("Code/keep.txt", "keep")
	b.write("Project/a.txt", "one")
	b.sync()
	projectID := b.driveID("Project")

	b.drive.edit(projectID, func(file *memoryFile) { file.parent = b.driveID("Code") })
	b.sync()

	b.assertLocal("Code/Project/a.txt", "one")
	assertPathMissing(t, b.root, "Project")
	b.assertMoves()
}

// ============================
// Both sides and failures
// ============================

func TestMovedOnBothSidesKeepsBothCopies(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")
	b.addDriveFolder("drive")

	b.rename("a.txt", "local/a.txt")
	b.drive.edit(idA, func(file *memoryFile) { file.parent = b.driveID("drive") })
	b.sync()

	b.assertLocal("drive/a.txt", "hello")
	b.assertLocal("local/a.txt", "hello")
	if got := b.driveID("drive/a.txt"); got != idA {
		t.Fatalf("drive/a.txt has drive ID %s, want %s", got, idA)
	}
	if got := b.driveID("local/a.txt"); got == idA {
		t.Fatalf("local/a.txt reused drive ID %s", idA)
	}
	b.assertNotOnDrive("a.txt")
}

func TestFailedMoveLeavesItemsAlone(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")

	b.rename("a.txt", "b.txt")
	b.drive.failMoves[idA] = errors.New("drive refused the move")
	err := b.trySync()

	if err == nil || !strings.Contains(err.Error(), "drive refused the move") {
		t.Fatalf("sync error = %v, want the move error", err)
	}
	b.assertDrive("a.txt", "hello")
	b.assertNotOnDrive("b.txt")
	if got := b.driveID("a.txt"); got != idA {
		t.Fatalf("a.txt drive ID changed from %s to %s", idA, got)
	}
	b.assertDriveCount(1)
	b.assertLocal("b.txt", "hello")
}

func TestCrashBeforeStateSaveMakesNoSecondMove(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")
	savedRemote, savedMetadata, savedToken := cloneRemoteFiles(b.remote), cloneMetadata(b.metadata), b.token

	b.rename("a.txt", "b.txt")
	if _, err := b.drive.MoveRemoteFile(context.Background(), idA, "b.txt", memoryRootID, memoryRootID); err != nil {
		t.Fatalf("simulated move failed: %v", err)
	}
	b.remote, b.metadata, b.token = savedRemote, savedMetadata, savedToken
	b.sync()

	b.assertMoves(idA)
	if got := b.driveID("b.txt"); got != idA {
		t.Fatalf("b.txt has drive ID %s, want %s", got, idA)
	}
	b.assertLocal("b.txt", "hello")
	assertPathMissing(t, b.root, "a.txt")
	b.assertDriveCount(1)
}

func TestCrashBeforeStateSaveMakesNoSecondLocalRename(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")
	savedRemote, savedMetadata, savedToken := cloneRemoteFiles(b.remote), cloneMetadata(b.metadata), b.token

	b.drive.edit(idA, func(file *memoryFile) { file.name = "b.txt" })
	b.rename("a.txt", "b.txt")
	b.remote, b.metadata, b.token = savedRemote, savedMetadata, savedToken
	b.sync()

	b.assertMoves()
	if got := b.driveID("b.txt"); got != idA {
		t.Fatalf("b.txt has drive ID %s, want %s", got, idA)
	}
	b.assertLocal("b.txt", "hello")
	assertPathMissing(t, b.root, "a.txt")
	b.assertDriveCount(1)
}

// ============================
// Dry run
// ============================

func TestDryRunListsMoveFromLocalRenameWithoutChangingAnything(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")

	b.rename("a.txt", "b.txt")
	var listed []types.SyncTask
	err := b.syncWith(SyncOptions{DryRun: true, OnTasks: func(tasks []types.SyncTask) { listed = tasks }})

	if err != nil {
		t.Fatalf("dry run failed: %v", err)
	}
	want := types.SyncTask{Action: types.ActionMoveRemote, FilePath: "a.txt", NewPath: "b.txt"}
	if len(listed) == 0 || listed[0] != want {
		t.Fatalf("listed tasks = %v, want first %v", listed, want)
	}
	b.assertMoves()
	b.assertLocal("b.txt", "hello")
	assertPathMissing(t, b.root, "a.txt")
	b.assertDrive("a.txt", "hello")
	if got := b.driveID("a.txt"); got != idA {
		t.Fatalf("a.txt drive ID changed from %s to %s", idA, got)
	}
}

func TestDryRunListsMoveFromDriveRenameWithoutChangingAnything(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	idA := b.driveID("a.txt")

	b.drive.edit(idA, func(file *memoryFile) { file.name = "c.txt" })
	var listed []types.SyncTask
	err := b.syncWith(SyncOptions{DryRun: true, OnTasks: func(tasks []types.SyncTask) { listed = tasks }})

	if err != nil {
		t.Fatalf("dry run failed: %v", err)
	}
	want := types.SyncTask{Action: types.ActionMoveLocal, FilePath: "a.txt", NewPath: "c.txt"}
	if len(listed) == 0 || listed[0] != want {
		t.Fatalf("listed tasks = %v, want first %v", listed, want)
	}
	b.assertLocal("a.txt", "hello")
	assertPathMissing(t, b.root, "c.txt")
	b.assertDrive("c.txt", "hello")
}

// ============================
// Watcher
// ============================

func TestWatcherLeavesMovedFileToSyncCycle(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "new.txt", "hello")
	metadata := map[string]*types.FileMetadata{
		"old.txt": {RemoteMD5Checksum: checksum("hello"), LocalMD5Checksum: checksum("hello")},
	}
	fakeDrive := &fakeDriveService{}
	sharedState := NewSharedState(types.DriveFileMap{}, metadata, "")
	cfg := &config.Config{RemoteFolderID: "root", IgnoreRegexps: []*regexp.Regexp{}}

	handleWatchEvent(fsnotify.Event{Name: filepath.Join(root, "new.txt"), Op: fsnotify.Create}, root, "new.txt", fakeDrive, sharedState, cfg, nil, nil)

	if len(fakeDrive.uploadCalls) != 0 {
		t.Fatalf("expected no upload for a moved file, got %#v", fakeDrive.uploadCalls)
	}
}

func TestWatcherLeavesSyncedContentToSyncCycle(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "a.txt", "hello")
	remoteFiles := types.DriveFileMap{"a.txt": {ID: "id-a", MD5Checksum: checksum("hello")}}
	metadata := map[string]*types.FileMetadata{
		"a.txt": {RemoteMD5Checksum: checksum("hello"), LocalMD5Checksum: checksum("hello")},
	}
	fakeDrive := &fakeDriveService{}
	sharedState := NewSharedState(remoteFiles, metadata, "")
	cfg := &config.Config{RemoteFolderID: "root", IgnoreRegexps: []*regexp.Regexp{}}

	handleWatchEvent(fsnotify.Event{Name: filepath.Join(root, "a.txt"), Op: fsnotify.Write}, root, "a.txt", fakeDrive, sharedState, cfg, nil, nil)

	if len(fakeDrive.uploadCalls) != 0 {
		t.Fatalf("expected no upload for synced content, got %#v", fakeDrive.uploadCalls)
	}
}

func TestForgetWatchesReportsEventsUnderNewName(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "A/sub/keep.txt", "keep")
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatalf("failed to create watcher: %v", err)
	}
	defer func() { _ = watcher.Close() }()
	if err := watchFolders(watcher, root, root, nil); err != nil {
		t.Fatalf("failed to watch: %v", err)
	}

	if err := os.Rename(filepath.Join(root, "A"), filepath.Join(root, "B")); err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	forgetWatches(watcher, filepath.Join(root, "B"))
	if err := watchFolders(watcher, root, filepath.Join(root, "B"), nil); err != nil {
		t.Fatalf("failed to watch renamed folder: %v", err)
	}
	collectEvents(watcher, 300*time.Millisecond)
	writeTestFile(t, root, "B/sub/new.txt", "new")

	seen := collectEvents(watcher, 500*time.Millisecond)
	if !seen[filepath.Join(root, "B", "sub", "new.txt")] {
		t.Fatalf("no event under the new name, got %v", seen)
	}
	for name := range seen {
		if strings.HasPrefix(name, filepath.Join(root, "A")) {
			t.Fatalf("event reported under the old name: %s", name)
		}
	}
}

func collectEvents(watcher *fsnotify.Watcher, wait time.Duration) map[string]bool {
	seen := make(map[string]bool)
	deadline := time.After(wait)
	for {
		select {
		case event := <-watcher.Events:
			seen[event.Name] = true
		case <-deadline:
			return seen
		}
	}
}

// ============================
// Failed local renames
// ============================

func setDirWritable(t *testing.T, root, relativePath string, writable bool) {
	t.Helper()
	mode := os.FileMode(0555)
	if writable {
		mode = 0755
	}
	if err := os.Chmod(filepath.Join(root, relativePath), mode); err != nil {
		t.Fatalf("failed to chmod %s: %v", relativePath, err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, relativePath), 0755) })
}

func skipWhenRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permissions do not block root")
	}
}

func TestFailedLocalRenameIsRetriedOnNextSyncFile(t *testing.T) {
	skipWhenRoot(t)
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.write("ro/keep.txt", "keep")
	b.sync()
	idA, roID := b.driveID("a.txt"), b.driveID("ro")

	setDirWritable(t, b.root, "ro", false)
	b.drive.edit(idA, func(file *memoryFile) { file.parent = roID })
	if err := b.trySync(); err == nil {
		t.Fatal("expected the failed rename to be reported")
	}
	b.assertLocal("a.txt", "hello")
	if remote := b.remote["a.txt"]; remote == nil || remote.ID != idA || b.remote["ro/a.txt"] != nil {
		t.Fatalf("saved state should keep a.txt under its old path, got %v", b.remote)
	}
	if b.token != "" {
		t.Fatalf("page token = %q, want empty so the next sync scans Drive in full", b.token)
	}

	setDirWritable(t, b.root, "ro", true)
	b.sync()

	b.assertLocal("ro/a.txt", "hello")
	assertPathMissing(t, b.root, "a.txt")
	assertPathMissing(t, b.root, ".trash")
	if got := b.driveID("ro/a.txt"); got != idA {
		t.Fatalf("ro/a.txt has drive ID %s, want %s", got, idA)
	}
	b.assertMoves()
}

func TestFailedLocalRenameIsRetriedOnNextSyncFolder(t *testing.T) {
	skipWhenRoot(t)
	b := newSyncBench(t)
	b.write("Project/a.txt", "one")
	b.write("ro/keep.txt", "keep")
	b.sync()
	projectID, roID := b.driveID("Project"), b.driveID("ro")

	setDirWritable(t, b.root, "ro", false)
	b.drive.edit(projectID, func(file *memoryFile) { file.parent = roID })
	if err := b.trySync(); err == nil {
		t.Fatal("expected the failed rename to be reported")
	}
	b.assertLocal("Project/a.txt", "one")
	if b.remote["Project"] == nil || b.remote["Project/a.txt"] == nil || b.remote["ro/Project"] != nil || b.remote["ro/Project/a.txt"] != nil {
		t.Fatalf("saved state should keep the folder and its child under the old paths, got %v", b.remote)
	}
	if b.remote["Project/a.txt"].Path != "Project/a.txt" {
		t.Fatalf("child Path = %q, want Project/a.txt", b.remote["Project/a.txt"].Path)
	}
	if b.token != "" {
		t.Fatalf("page token = %q, want empty so the next sync scans Drive in full", b.token)
	}

	setDirWritable(t, b.root, "ro", true)
	b.sync()

	b.assertLocal("ro/Project/a.txt", "one")
	assertPathMissing(t, b.root, "Project")
	assertPathMissing(t, b.root, ".trash")
	if got := b.driveID("ro/Project"); got != projectID {
		t.Fatalf("ro/Project has drive ID %s, want %s", got, projectID)
	}
	b.assertMoves()
}

// ============================
// Move logs
// ============================

func captureInfoMessages(t *testing.T) *[]string {
	t.Helper()
	var messages []string
	logger.SetEventSink(func(_, _, message string, _ map[string]any) {
		messages = append(messages, message)
	})
	t.Cleanup(func() { logger.SetEventSink(nil) })
	return &messages
}

func countContaining(messages []string, text string) int {
	count := 0
	for _, message := range messages {
		if strings.Contains(message, text) {
			count++
		}
	}
	return count
}

func TestDryRunLogsEachMoveOnce(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	b.rename("a.txt", "b.txt")
	messages := captureInfoMessages(t)

	if err := b.syncWith(SyncOptions{DryRun: true}); err != nil {
		t.Fatalf("dry run failed: %v", err)
	}

	if got := countContaining(*messages, "[DRY-RUN] MOVE_REMOTE: a.txt -> b.txt"); got != 1 {
		t.Fatalf("dry run logged the move %d times, want 1: %v", got, *messages)
	}
}

func TestRealRunLogsNoDryRunMoveLine(t *testing.T) {
	b := newSyncBench(t)
	b.write("a.txt", "hello")
	b.sync()
	b.rename("a.txt", "b.txt")
	messages := captureInfoMessages(t)

	b.sync()

	if got := countContaining(*messages, "[DRY-RUN]"); got != 0 {
		t.Fatalf("real run logged %d dry-run lines", got)
	}
}
