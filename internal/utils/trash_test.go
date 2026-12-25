package utils

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/api/googleapi"
)

func TestTrashPathPreservesOriginalPathAndRestores(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "notes", "project", "plan.txt")
	if err := os.MkdirAll(filepath.Dir(original), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}

	entry, err := TrashPath(root, original)
	if err != nil {
		t.Fatalf("trash path: %v", err)
	}
	if entry.OriginalPath != "notes/project/plan.txt" {
		t.Fatalf("unexpected original path: %s", entry.OriginalPath)
	}
	if _, err := os.Stat(entry.TrashPath); err != nil {
		t.Fatalf("trashed payload missing: %v", err)
	}

	entries, err := ListTrash(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("list trash: entries=%d err=%v", len(entries), err)
	}
	if _, err := RestoreTrash(root, entry.ID); err != nil {
		t.Fatalf("restore trash: %v", err)
	}
	content, err := os.ReadFile(original)
	if err != nil || string(content) != "keep me" {
		t.Fatalf("restored content=%q err=%v", content, err)
	}
}

func TestRestoreTrashRefusesOverwrite(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "same.txt")
	if err := os.WriteFile(original, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	entry, err := TrashPath(root, original)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreTrash(root, entry.ID); err == nil {
		t.Fatal("expected restore to refuse overwrite")
	}
}

func TestPathWithinRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	if pathWithin(root, filepath.Join(root, "..", "outside")) {
		t.Fatal("expected traversal outside root to be rejected")
	}
	if !pathWithin(root, filepath.Join(root, "nested", "file")) {
		t.Fatal("expected nested path to be accepted")
	}
}

func TestRestoreTrashRejectsSymlinkDestinationEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	originalDirectory := filepath.Join(root, "notes")
	if err := os.MkdirAll(originalDirectory, 0755); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(originalDirectory, "secret.txt")
	if err := os.WriteFile(original, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	entry, err := TrashPath(root, original)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(originalDirectory); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, originalDirectory); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := RestoreTrash(root, entry.ID); err == nil {
		t.Fatal("expected symlink destination to be rejected")
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); !os.IsNotExist(err) {
		t.Fatalf("restore escaped sync root: %v", err)
	}
}

type fakeUntrasher struct {
	err   error
	calls []string
}

func (f *fakeUntrasher) UntrashRemoteFile(_ context.Context, fileID string) error {
	f.calls = append(f.calls, fileID)
	return f.err
}

func writeLegacyManifest(t *testing.T, root string, id string, manifest string) {
	t.Helper()
	folder := filepath.Join(root, ".trash", "17-12-2026", id)
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, trashManifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
}

func recordOneDriveTrash(t *testing.T, root string) TrashEntry {
	t.Helper()
	entry, err := RecordDriveTrash(root, "Work/a.jpg", "file-1", false, time.Now())
	if err != nil {
		t.Fatalf("record drive trash: %v", err)
	}
	return entry
}

func TestRecordDriveTrashRoundTrip(t *testing.T) {
	root := t.TempDir()
	recorded := recordOneDriveTrash(t, root)

	entries, err := ListTrash(root)
	if err != nil {
		t.Fatalf("list trash: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected one entry, got %d", len(entries))
	}
	if entries[0].Location != TrashLocationDrive || entries[0].DriveFileID != "file-1" || entries[0].ID != recorded.ID {
		t.Fatalf("unexpected drive entry: %+v", entries[0])
	}
}

func TestListTrashReadsManifestWithoutLocationAsLocal(t *testing.T) {
	root := t.TempDir()
	writeLegacyManifest(t, root, "20261217T100000.000000000", `{"id":"20261217T100000.000000000","originalPath":"a.txt","trashPath":"x","deletedAt":"2026-12-17T10:00:00Z","isDirectory":false}`)

	entries, err := ListTrash(root)
	if err != nil {
		t.Fatalf("list trash: %v", err)
	}
	if len(entries) != 1 || entries[0].Location != TrashLocationLocal {
		t.Fatalf("expected legacy manifest to read as local, got %+v", entries)
	}
}

func TestRestoreEntriesRemovesEntryOnSuccess(t *testing.T) {
	root := t.TempDir()
	recordOneDriveTrash(t, root)
	entries, _ := ListTrash(root)
	drive := &fakeUntrasher{}

	results := RestoreEntries(context.Background(), root, entries, drive)

	if results[0].Err != nil {
		t.Fatalf("expected success, got %v", results[0].Err)
	}
	if len(drive.calls) != 1 || drive.calls[0] != "file-1" {
		t.Fatalf("expected untrash of file-1, got %v", drive.calls)
	}
	remaining, _ := ListTrash(root)
	if len(remaining) != 0 {
		t.Fatalf("expected entry folder removed, got %d entries", len(remaining))
	}
}

func TestRestoreEntriesKeepsEntryOnGenericError(t *testing.T) {
	root := t.TempDir()
	recordOneDriveTrash(t, root)
	entries, _ := ListTrash(root)
	drive := &fakeUntrasher{err: errors.New("network down")}

	results := RestoreEntries(context.Background(), root, entries, drive)

	if results[0].Err == nil {
		t.Fatal("expected generic error to be returned")
	}
	remaining, _ := ListTrash(root)
	if len(remaining) != 1 {
		t.Fatalf("expected entry kept, got %d entries", len(remaining))
	}
}

func TestRestoreEntriesReportsGoneWhenDriveReturnsNotFound(t *testing.T) {
	root := t.TempDir()
	recordOneDriveTrash(t, root)
	entries, _ := ListTrash(root)
	notFound := fmt.Errorf("untrash remote file failed: %w", &googleapi.Error{Code: http.StatusNotFound})
	drive := &fakeUntrasher{err: notFound}

	results := RestoreEntries(context.Background(), root, entries, drive)

	const expected = "no longer in Google Drive trash (emptied, or older than 30 days)"
	if results[0].Err == nil || results[0].Err.Error() != expected {
		t.Fatalf("expected exact not-found text, got %v", results[0].Err)
	}
	remaining, _ := ListTrash(root)
	if len(remaining) != 1 {
		t.Fatalf("expected entry kept, got %d entries", len(remaining))
	}
}

func TestRestoreEntriesNeedsDriveLogin(t *testing.T) {
	root := t.TempDir()
	recordOneDriveTrash(t, root)
	entries, _ := ListTrash(root)

	results := RestoreEntries(context.Background(), root, entries, nil)

	if !errors.Is(results[0].Err, ErrGoogleLoginUnavailable) {
		t.Fatalf("expected login error, got %v", results[0].Err)
	}
}

func TestRestoreEntriesRestoresLocalEntry(t *testing.T) {
	root := t.TempDir()
	original := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(original, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := MoveToTrash(root, original); err != nil {
		t.Fatalf("move to trash: %v", err)
	}
	entries, _ := ListTrash(root)

	results := RestoreEntries(context.Background(), root, entries, nil)

	if results[0].Err != nil {
		t.Fatalf("expected local restore, got %v", results[0].Err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("expected restored file: %v", err)
	}
}

func TestMatchTrashMatchesParentFolderPattern(t *testing.T) {
	entries := []TrashEntry{
		{ID: "1", OriginalPath: "Work/career /a.jpg"},
		{ID: "2", OriginalPath: "Work/career /sub/b.jpg"},
		{ID: "3", OriginalPath: "Work/other/c.jpg"},
	}

	matched := MatchTrash(entries, "Work/career *")

	if len(matched) != 2 || matched[0].ID != "1" || matched[1].ID != "2" {
		t.Fatalf("unexpected matches: %+v", matched)
	}
}

func TestListTrashSkipsCorruptManifestAndKeepsOthers(t *testing.T) {
	root := t.TempDir()
	recorded := recordOneDriveTrash(t, root)
	writeLegacyManifest(t, root, "20261217T100000.000000000", `{"id": broken`)

	entries, err := ListTrash(root)
	if err != nil {
		t.Fatalf("expected corrupt manifest to be skipped, got %v", err)
	}
	if len(entries) != 1 || entries[0].ID != recorded.ID {
		t.Fatalf("expected only the readable entry, got %+v", entries)
	}
}
