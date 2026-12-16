package tui

import (
	"errors"
	"testing"

	"gdrive-bisync/internal/utils"
)

func sampleTrash() []utils.TrashEntry {
	return []utils.TrashEntry{
		{ID: "a", OriginalPath: "Docs/Report.txt", Location: utils.TrashLocationLocal},
		{ID: "b", OriginalPath: "Photos/cat.jpg", Location: utils.TrashLocationDrive},
		{ID: "c", OriginalPath: "docs/notes.md", Location: utils.TrashLocationDrive},
	}
}

func idsOf(entries []utils.TrashEntry) []string {
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func sameIDs(got []utils.TrashEntry, want ...string) bool {
	ids := idsOf(got)
	if len(ids) != len(want) {
		return false
	}
	for i := range ids {
		if ids[i] != want[i] {
			return false
		}
	}
	return true
}

func TestVisibleTrashFiltersCaseInsensitivePath(t *testing.T) {
	if got := visibleTrash(sampleTrash(), "DOCS"); !sameIDs(got, "a", "c") {
		t.Fatalf("unexpected filtered ids: %v", idsOf(got))
	}
	if got := visibleTrash(sampleTrash(), ""); !sameIDs(got, "a", "b", "c") {
		t.Fatalf("empty filter should keep all entries: %v", idsOf(got))
	}
}

func TestToggleMarkAddsAndRemoves(t *testing.T) {
	marks := map[string]bool{}
	toggleMark(marks, "a")
	if !marks["a"] {
		t.Fatal("expected first toggle to mark entry")
	}
	toggleMark(marks, "a")
	if marks["a"] {
		t.Fatal("expected second toggle to unmark entry")
	}
}

func TestMarkAllMarksThenClears(t *testing.T) {
	marks := map[string]bool{}
	shown := sampleTrash()[:2]
	markAll(marks, shown)
	if !marks["a"] || !marks["b"] || marks["c"] {
		t.Fatalf("expected shown entries marked only: %v", marks)
	}
	markAll(marks, shown)
	if len(marks) != 0 {
		t.Fatalf("expected marks cleared when all shown were marked: %v", marks)
	}
}

func TestSelectedEntriesUsesCursorWithoutMarks(t *testing.T) {
	shown := sampleTrash()
	if got := selectedEntries(shown, map[string]bool{}, 1); !sameIDs(got, "b") {
		t.Fatalf("expected cursor entry, got %v", idsOf(got))
	}
	if got := selectedEntries(shown, map[string]bool{}, 9); len(got) != 0 {
		t.Fatalf("out-of-range cursor should select nothing, got %v", idsOf(got))
	}
}

func TestSelectedEntriesPrefersMarks(t *testing.T) {
	marks := map[string]bool{"a": true, "c": true}
	if got := selectedEntries(sampleTrash(), marks, 1); !sameIDs(got, "a", "c") {
		t.Fatalf("expected marked entries, got %v", idsOf(got))
	}
}

func TestCountDriveCountsDriveEntries(t *testing.T) {
	if got := countDrive(sampleTrash()); got != 2 {
		t.Fatalf("expected 2 drive entries, got %d", got)
	}
}

func TestRestoreSummaryReportsFailures(t *testing.T) {
	results := []utils.RestoreResult{
		{Entry: utils.TrashEntry{ID: "a"}},
		{Entry: utils.TrashEntry{ID: "b"}, Err: errors.New("Google login unavailable")},
	}
	want := "Restored 1 of 2: Google login unavailable"
	if got := restoreSummary(results); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRestoreSummaryWithoutFailures(t *testing.T) {
	results := []utils.RestoreResult{{Entry: utils.TrashEntry{ID: "a"}}}
	if got := restoreSummary(results); got != "Restored 1 of 1" {
		t.Fatalf("unexpected summary: %q", got)
	}
}
