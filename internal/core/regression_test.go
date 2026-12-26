package core

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/api/drive/v3"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/types"
	"gdrive-bisync/internal/utils"
)

// ============================
// In-memory Drive
// ============================

const (
	memoryRootID = "0A-real-root-id"
	folderMime   = "application/vnd.google-apps.folder"
	documentMime = "application/vnd.google-apps.document"
)

type memoryFile struct {
	id, name, parent, content, mime string
	trashed                         bool
	modified                        time.Time
}

type memoryDrive struct {
	mu          sync.Mutex
	files       map[string]*memoryFile
	changes     []string
	nextID      int
	failUploads map[string]error
	failMoves   map[string]error
	moveCalls   []string
	fullScans   int
	clockMu     sync.Mutex
	lastStamp   time.Time
}

func newMemoryDrive() *memoryDrive {
	return &memoryDrive{files: map[string]*memoryFile{}, failUploads: map[string]error{}, failMoves: map[string]error{}}
}

// stamp returns the modification time for a change. The wall clock can return the
// same value for quick successive calls (Windows has a coarse clock), and Drive
// breaks ties between duplicates by modification time, so every stamp is forced
// to be strictly later than the previous one.
func (d *memoryDrive) stamp() time.Time {
	d.clockMu.Lock()
	defer d.clockMu.Unlock()
	now := time.Now()
	if !now.After(d.lastStamp) {
		now = d.lastStamp.Add(time.Microsecond)
	}
	d.lastStamp = now
	return now
}

func (d *memoryDrive) add(parent, name, content, mime string) string {
	if parent == "root" {
		parent = memoryRootID
	}
	d.nextID++
	id := fmt.Sprintf("id-%d", d.nextID)
	d.files[id] = &memoryFile{id: id, name: name, parent: parent, content: content, mime: mime, modified: d.stamp()}
	d.changes = append(d.changes, id)
	return id
}

func (d *memoryDrive) edit(id string, update func(*memoryFile)) {
	update(d.files[id])
	d.files[id].modified = d.stamp()
	d.changes = append(d.changes, id)
}

func (d *memoryDrive) item(file *memoryFile) *drive.File {
	item := &drive.File{Id: file.id, Name: file.name, Parents: []string{file.parent}, MimeType: file.mime, Trashed: d.isTrashed(file), ModifiedTime: file.modified.Format(time.RFC3339Nano)}
	if !strings.HasPrefix(file.mime, "application/vnd.google-apps.") {
		item.Md5Checksum = checksum(file.content)
	}
	return item
}

func (d *memoryDrive) isTrashed(file *memoryFile) bool {
	for file != nil {
		if file.trashed {
			return true
		}
		file = d.files[file.parent]
	}
	return false
}

// pathOf returns the path of a file under the sync root, and false for files outside it.
func (d *memoryDrive) pathOf(file *memoryFile) (string, bool) {
	path, parent := file.name, d.files[file.parent]
	root := file.parent
	for parent != nil {
		path = parent.name + "/" + path
		root = parent.parent
		parent = d.files[parent.parent]
	}
	return path, root == memoryRootID
}

func (d *memoryDrive) paths() map[string]string {
	found := map[string]string{}
	for _, file := range d.files {
		if d.isTrashed(file) {
			continue
		}
		if path, underRoot := d.pathOf(file); underRoot {
			found[path] = file.content
		}
	}
	return found
}

func (d *memoryDrive) idAt(path string) string {
	for _, file := range d.files {
		if d.isTrashed(file) {
			continue
		}
		if filePath, underRoot := d.pathOf(file); underRoot && filePath == path {
			return file.id
		}
	}
	return ""
}

func checksum(content string) string {
	sum := md5.Sum([]byte(content))
	return hex.EncodeToString(sum[:])
}

func (d *memoryDrive) GetStartPageToken(context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return fmt.Sprint(len(d.changes)), nil
}

func (d *memoryDrive) FetchChanges(_ context.Context, request api.FetchChangesRequest) (*api.FetchChangesResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var start int
	if _, err := fmt.Sscan(request.PageToken, &start); err != nil {
		return nil, err
	}
	result := &api.FetchChangesResult{NewPageToken: fmt.Sprint(len(d.changes))}
	for _, id := range d.changes[start:] {
		result.Changes = append(result.Changes, &drive.Change{FileId: id, File: d.item(d.files[id])})
	}
	return result, nil
}

func (d *memoryDrive) ListFilesRecursive(context.Context, api.ListFilesRequest) (types.DriveFileMap, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fullScans++
	found := types.DriveFileMap{}
	var walk func(parent, prefix string)
	walk = func(parent, prefix string) {
		for _, file := range d.files {
			if file.parent != parent || file.trashed {
				continue
			}
			path := filepath.Join(prefix, file.name)
			entry := api.BuildDriveFile(path, d.item(file))
			found.Merge(path, entry)
			if entry.IsDirectory {
				walk(file.id, path)
			}
		}
	}
	walk(memoryRootID, "")
	return found, nil
}

func (d *memoryDrive) GetFile(_ context.Context, id string) (*types.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id == "root" {
		return &types.DriveFile{ID: memoryRootID, IsDirectory: true}, nil
	}
	file := d.files[id]
	if file == nil || d.isTrashed(file) {
		return nil, api.ErrFileGone
	}
	return api.BuildDriveFile("", d.item(file)), nil
}

func (d *memoryDrive) DownloadFile(_ context.Context, request api.DownloadFileRequest) error {
	d.mu.Lock()
	file := d.files[request.FileID]
	d.mu.Unlock()
	if strings.HasPrefix(file.mime, "application/vnd.google-apps.") {
		return errors.New("fileNotDownloadable")
	}
	if request.BeforeReplace != nil {
		if err := request.BeforeReplace(); err != nil {
			return err
		}
	}
	return os.WriteFile(request.DestinationPath, []byte(file.content), 0644)
}

func (d *memoryDrive) UploadOrUpdateFile(_ context.Context, request api.UploadFileRequest) (*types.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.failUploads[request.RemotePath]; err != nil {
		return nil, err
	}
	content, err := os.ReadFile(request.LocalPath)
	if err != nil {
		return nil, err
	}
	id := request.FileID
	if id == "" {
		id = d.add(request.FolderID, request.Name, string(content), "text/plain")
	} else {
		d.edit(id, func(file *memoryFile) { file.content = string(content) })
	}
	return api.BuildDriveFile(request.RemotePath, d.item(d.files[id])), nil
}

func (d *memoryDrive) CreateFolder(_ context.Context, request api.CreateFolderRequest) (*types.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := d.add(request.ParentFolderID, request.FolderName, "", folderMime)
	return api.BuildDriveFile(request.RemotePath, d.item(d.files[id])), nil
}

func (d *memoryDrive) MoveRemoteFile(_ context.Context, id, newName, _, newParentID string) (*types.DriveFile, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.failMoves[id]; err != nil {
		return nil, err
	}
	if newParentID == "root" {
		newParentID = memoryRootID
	}
	d.moveCalls = append(d.moveCalls, id)
	d.edit(id, func(file *memoryFile) {
		file.name = newName
		file.parent = newParentID
	})
	return api.BuildDriveFile("", d.item(d.files[id])), nil
}

func (d *memoryDrive) TrashRemoteFile(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.edit(id, func(file *memoryFile) { file.trashed = true })
	return nil
}

func (d *memoryDrive) UntrashRemoteFile(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.edit(id, func(file *memoryFile) { file.trashed = false })
	return nil
}

// ============================
// Harness
// ============================

type syncBench struct {
	t        *testing.T
	root     string
	drive    *memoryDrive
	cfg      *config.Config
	remote   types.DriveFileMap
	metadata map[string]*types.FileMetadata
	token    string
}

func newSyncBench(t *testing.T) *syncBench {
	transferRetryDelay = time.Millisecond
	root := t.TempDir()
	cfg := testConfig(root)
	cfg.IgnoreRegexps = append(cfg.IgnoreRegexps, trashIgnorePattern)
	return &syncBench{t: t, root: root, drive: newMemoryDrive(), cfg: cfg, remote: types.DriveFileMap{}, metadata: map[string]*types.FileMetadata{}}
}

func (b *syncBench) trySync() error {
	return Sync(context.Background(), b.drive, b.remote, b.metadata, b.cfg, &b.token, nil, nil, SyncOptions{})
}

func (b *syncBench) sync() {
	b.t.Helper()
	if err := b.trySync(); err != nil {
		b.t.Fatalf("sync failed: %v", err)
	}
}

func (b *syncBench) write(path, content string) {
	b.t.Helper()
	writeTestFile(b.t, b.root, path, content)
}

func (b *syncBench) assertLocal(path, want string) {
	b.t.Helper()
	content, err := os.ReadFile(filepath.Join(b.root, path))
	if err != nil || string(content) != want {
		b.t.Fatalf("local %s = %q (%v), want %q", path, content, err, want)
	}
}

func (b *syncBench) assertDrive(path, want string) {
	b.t.Helper()
	content, exists := b.drive.paths()[path]
	if !exists || content != want {
		b.t.Fatalf("drive %s = %q (exists %v), want %q; drive has %v", path, content, exists, want, b.drive.paths())
	}
}

// remoteEntry returns the remote entry for a slash-separated path, or nil. The remote
// map is keyed by native separators, so the path is converted first.
func (b *syncBench) remoteEntry(slashPath string) *types.DriveFile {
	return b.remote[filepath.FromSlash(slashPath)]
}

// remoteID returns the ID of a remote entry that must exist.
func (b *syncBench) remoteID(slashPath string) string {
	b.t.Helper()
	entry := b.remoteEntry(slashPath)
	if entry == nil {
		b.t.Fatalf("no remote entry for %s; remote has %v", slashPath, b.remote)
	}
	return entry.ID
}

func (b *syncBench) assertNotOnDrive(path string) {
	b.t.Helper()
	if _, exists := b.drive.paths()[path]; exists {
		b.t.Fatalf("drive still has %s", path)
	}
}

// ============================
// Regressions
// ============================

func TestSyncUploadsEditMadeWhileStopped(t *testing.T) {
	b := newSyncBench(t)
	b.write("note.txt", "one")
	b.sync()
	b.write("note.txt", "second version")
	b.sync()
	b.assertDrive("note.txt", "second version")
}

func TestSyncDownloadsDriveEditOfFileThatStartedIdentical(t *testing.T) {
	b := newSyncBench(t)
	b.write("note.txt", "same")
	id := b.drive.add(memoryRootID, "note.txt", "same", "text/plain")
	b.sync()
	b.drive.edit(id, func(file *memoryFile) { file.content = "edited on drive" })
	b.sync()
	b.assertLocal("note.txt", "edited on drive")
}

func TestSyncDownloadsNewDriveFilesInRootAndNewFolders(t *testing.T) {
	b := newSyncBench(t)
	b.write("seed.txt", "seed")
	b.sync()
	b.drive.add(memoryRootID, "root.txt", "in root", "text/plain")
	folder := b.drive.add(memoryRootID, "Fresh", "", folderMime)
	b.drive.add(folder, "inside.txt", "in folder", "text/plain")
	b.sync()
	b.assertLocal("root.txt", "in root")
	b.assertLocal("Fresh/inside.txt", "in folder")
	b.assertLocal("seed.txt", "seed")
}

func TestSyncDownloadsWholeFolderMovedIntoScope(t *testing.T) {
	b := newSyncBench(t)
	folder := b.drive.add("elsewhere", "Moved", "", folderMime)
	b.drive.add(folder, "old.txt", "old", "text/plain")
	b.write("seed.txt", "seed")
	b.sync()
	b.drive.edit(folder, func(file *memoryFile) { file.parent = memoryRootID })
	b.sync()
	b.assertLocal("Moved/old.txt", "old")
}

func TestSyncFollowsRenamesMadeOnDrive(t *testing.T) {
	b := newSyncBench(t)
	id := b.drive.add(memoryRootID, "before.txt", "text", "text/plain")
	folder := b.drive.add(memoryRootID, "Old", "", folderMime)
	b.drive.add(folder, "child.txt", "child", "text/plain")
	b.sync()
	b.drive.edit(id, func(file *memoryFile) { file.name = "after.txt" })
	b.drive.edit(folder, func(file *memoryFile) { file.name = "New" })
	b.sync()
	b.sync()
	b.assertLocal("after.txt", "text")
	b.assertLocal("New/child.txt", "child")
	b.assertDrive("after.txt", "text")
	b.assertDrive("New/child.txt", "child")
	b.assertNotOnDrive("before.txt")
	b.assertNotOnDrive("Old/child.txt")
	assertPathMissing(t, b.root, "before.txt")
	assertPathMissing(t, b.root, "Old")
}

func TestSyncKeepsReplacementAndSwappedFiles(t *testing.T) {
	b := newSyncBench(t)
	old := b.drive.add(memoryRootID, "doc.txt", "old", "text/plain")
	first := b.drive.add(memoryRootID, "a.txt", "A", "text/plain")
	second := b.drive.add(memoryRootID, "b.txt", "B", "text/plain")
	b.sync()
	b.drive.add(memoryRootID, "doc.txt", "replacement", "text/plain")
	b.drive.edit(old, func(file *memoryFile) { file.trashed = true })
	b.drive.edit(first, func(file *memoryFile) { file.name = "b.txt" })
	b.drive.edit(second, func(file *memoryFile) { file.name = "a.txt" })
	b.sync()
	b.sync()
	b.assertLocal("doc.txt", "replacement")
	b.assertDrive("doc.txt", "replacement")
	b.assertLocal("a.txt", "B")
	b.assertLocal("b.txt", "A")
}

func TestSyncKeepsCopyOfUnsyncedEditBeforeDownload(t *testing.T) {
	b := newSyncBench(t)
	b.write("note.txt", "never uploaded")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(b.root, "note.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	b.drive.add(memoryRootID, "note.txt", "newer on drive", "text/plain")
	b.sync()
	b.assertLocal("note.txt", "newer on drive")
	entries, err := utils.ListTrash(b.root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected the local copy in trash, got %v (%v)", entries, err)
	}
	kept, err := os.ReadFile(entries[0].TrashPath)
	if err != nil || string(kept) != "never uploaded" {
		t.Fatalf("trash copy = %q (%v)", kept, err)
	}
}

func TestSyncKeepsNewLocalFileInFolderDeletedOnDrive(t *testing.T) {
	b := newSyncBench(t)
	b.write("Work/synced.txt", "synced")
	b.write("Other/keep.txt", "keep")
	b.sync()
	b.write("Work/new.txt", "new")
	b.drive.edit(b.remote["Work"].ID, func(file *memoryFile) { file.trashed = true })
	b.sync()
	b.sync()
	b.assertLocal("Work/new.txt", "new")
	b.assertDrive("Work/new.txt", "new")
	assertPathMissing(t, b.root, "Work/synced.txt")
	b.assertNotOnDrive("Work/synced.txt")
}

func TestSyncKeepsNewDriveFileInFolderDeletedLocally(t *testing.T) {
	b := newSyncBench(t)
	b.write("Work/synced.txt", "synced")
	b.sync()
	b.drive.add(b.remote["Work"].ID, "new.txt", "new", "text/plain")
	if err := os.RemoveAll(filepath.Join(b.root, "Work")); err != nil {
		t.Fatal(err)
	}
	b.sync()
	b.sync()
	b.assertLocal("Work/new.txt", "new")
	b.assertDrive("Work/new.txt", "new")
	b.assertNotOnDrive("Work/synced.txt")
}

func TestSyncTakesDriveFolderThatReplacedUnchangedFile(t *testing.T) {
	b := newSyncBench(t)
	id := b.drive.add(memoryRootID, "notes", "text", "text/plain")
	b.sync()
	b.drive.edit(id, func(file *memoryFile) { file.trashed = true })
	folder := b.drive.add(memoryRootID, "notes", "", folderMime)
	b.drive.add(folder, "page.txt", "page", "text/plain")
	b.sync()
	b.assertLocal("notes/page.txt", "page")
	b.assertDrive("notes/page.txt", "page")
}

func TestSyncKeepsLocalFileWhenOneOfTwoDuplicatesIsTrashed(t *testing.T) {
	b := newSyncBench(t)
	b.drive.add(memoryRootID, "twin.txt", "first", "text/plain")
	newest := b.drive.add(memoryRootID, "twin.txt", "second", "text/plain")
	b.sync()
	b.assertLocal("twin.txt", "second")
	b.drive.edit(newest, func(file *memoryFile) { file.trashed = true })
	b.sync()
	b.assertLocal("twin.txt", "first")
	b.assertDrive("twin.txt", "first")
}

func TestSyncFindsSecondDuplicateAfterLocalMoveTrashesTheFirst(t *testing.T) {
	b := newSyncBench(t)
	b.write("twin.txt", "first")
	b.sync()
	b.drive.add(memoryRootID, "twin.txt", "second", "text/plain")
	b.sync()
	if err := os.Rename(filepath.Join(b.root, "twin.txt"), filepath.Join(b.root, "moved.txt")); err != nil {
		t.Fatal(err)
	}
	b.sync()
	b.sync()
	b.assertDrive("moved.txt", "second")
	b.assertLocal("twin.txt", "first")
	b.assertDrive("twin.txt", "first")
}

func TestSyncFollowsChangesInBothFoldersWithTheSameName(t *testing.T) {
	b := newSyncBench(t)
	first := b.drive.add(memoryRootID, "twin", "", folderMime)
	second := b.drive.add(memoryRootID, "twin", "", folderMime)
	b.sync()

	b.drive.add(first, "one.txt", "one", "text/plain")
	b.drive.add(second, "two.txt", "two", "text/plain")
	b.sync()
	b.assertLocal("twin/one.txt", "one")
	b.assertLocal("twin/two.txt", "two")

	for _, folder := range []string{first, second} {
		b.drive.edit(folder, func(file *memoryFile) { file.trashed = true })
		b.sync()
	}
	for _, name := range []string{"twin/one.txt", "twin/two.txt"} {
		if _, err := os.Stat(filepath.Join(b.root, name)); !os.IsNotExist(err) {
			t.Fatalf("%s must follow its folder to the trash (%v)", name, err)
		}
	}
}

func TestSyncTakesDriveFileThatReplacedUnchangedNestedFolder(t *testing.T) {
	b := newSyncBench(t)
	b.write("a/b/c/deep.txt", "deep")
	b.sync()
	b.write("elsewhere.txt", "unrelated")
	parent := b.remoteID("a")
	b.drive.edit(b.remoteID("a/b"), func(file *memoryFile) { file.trashed = true })
	b.drive.add(parent, "b", "now a file", "text/plain")
	b.sync()
	b.assertLocal("a/b", "now a file")
	b.assertDrive("a/b", "now a file")
}

func TestSyncSkipsGoogleDocsAndKeepsTheirFolder(t *testing.T) {
	b := newSyncBench(t)
	folder := b.drive.add(memoryRootID, "Docs", "", folderMime)
	b.drive.add(folder, "Plan", "", documentMime)
	b.drive.add(folder, "file.txt", "file", "text/plain")
	b.sync()
	b.assertLocal("Docs/file.txt", "file")
	if err := os.RemoveAll(filepath.Join(b.root, "Docs")); err != nil {
		t.Fatal(err)
	}
	b.sync()
	b.assertDrive("Docs/Plan", "")
	b.assertNotOnDrive("Docs/file.txt")
}

func TestSyncContinuesAfterOneFailedUpload(t *testing.T) {
	b := newSyncBench(t)
	b.write("bad.txt", "bad")
	b.write("good.txt", "good")
	uploadErr := errors.New("rejected")
	b.drive.failUploads["bad.txt"] = uploadErr
	if err := b.trySync(); !errors.Is(err, uploadErr) {
		t.Fatalf("expected the upload error, got %v", err)
	}
	b.assertDrive("good.txt", "good")
	delete(b.drive.failUploads, "bad.txt")
	b.sync()
	b.assertDrive("bad.txt", "bad")
}

func TestSyncHoldsOnlyDeletionsOverTheLimit(t *testing.T) {
	b := newSyncBench(t)
	for index := range 5 {
		b.write(fmt.Sprintf("Big/%d.txt", index), fmt.Sprint(index))
	}
	b.sync()
	b.cfg.MaxDeletionsPerSync = 3
	if err := os.RemoveAll(filepath.Join(b.root, "Big")); err != nil {
		t.Fatal(err)
	}
	b.write("fresh.txt", "fresh")
	if err := b.trySync(); err == nil || !strings.Contains(err.Error(), "planned 5 deletions") {
		t.Fatalf("expected the folder to count as 5 deletions, got %v", err)
	}
	b.assertDrive("Big/0.txt", "0")
	b.assertDrive("fresh.txt", "fresh")
}

func TestSyncMovedFolderDoesNotHitTheDeletionLimit(t *testing.T) {
	b := newSyncBench(t)
	for index := range 5 {
		b.write(fmt.Sprintf("Big/%d.txt", index), fmt.Sprint(index))
	}
	b.sync()
	b.cfg.MaxDeletionsPerSync = 1
	if err := os.Rename(filepath.Join(b.root, "Big"), filepath.Join(b.root, "Renamed")); err != nil {
		t.Fatal(err)
	}
	b.sync()
	b.assertDrive("Renamed/4.txt", "4")
	b.assertNotOnDrive("Big/4.txt")
}

// linkFolder falls back to a junction, because Windows allows symlinks only with extra rights.
func linkFolder(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		err = exec.Command("cmd", "/c", "mklink", "/J", link, target).Run()
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSyncLeavesDriveFolderAloneWhenLocalFolderBecomesSymlink(t *testing.T) {
	b := newSyncBench(t)
	b.write("Photos/one.jpg", "one")
	b.sync()
	outside := filepath.Join(t.TempDir(), "Photos")
	if err := os.Rename(filepath.Join(b.root, "Photos"), outside); err != nil {
		t.Fatal(err)
	}
	linkFolder(t, outside, filepath.Join(b.root, "Photos"))
	b.sync()
	b.assertDrive("Photos/one.jpg", "one")
}

func TestSyncDryRunChangesNothing(t *testing.T) {
	b := newSyncBench(t)
	b.write("local.txt", "local")
	b.drive.add(memoryRootID, "remote.txt", "remote", "text/plain")
	if err := Sync(context.Background(), b.drive, b.remote, b.metadata, b.cfg, &b.token, nil, nil, SyncOptions{DryRun: true}); err != nil {
		t.Fatal(err)
	}
	b.assertNotOnDrive("local.txt")
	assertPathMissing(t, b.root, "remote.txt")
	if len(b.metadata) != 0 || len(b.remote) != 0 {
		t.Fatalf("dry run changed the state: %v %v", b.metadata, b.remote)
	}
}

func TestSyncSettlesWithoutFurtherChanges(t *testing.T) {
	b := newSyncBench(t)
	b.write("Work/a.txt", "a")
	b.drive.add(memoryRootID, "b.txt", "b", "text/plain")
	b.sync()
	b.sync()
	before, scans := len(b.drive.changes), b.drive.fullScans
	b.sync()
	if len(b.drive.changes) != before || b.drive.fullScans != scans {
		t.Fatalf("idle sync still works: changes %d->%d, scans %d->%d", before, len(b.drive.changes), scans, b.drive.fullScans)
	}
}

var trashIgnorePattern = regexp.MustCompile(`(^|.*[\\/])\.trash([\\/].*|$)`)
