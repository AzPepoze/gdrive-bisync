package main

import (
	"reflect"
	"testing"

	"gdrive-bisync/internal/utils"
)

func TestSelectTrashByIDsReturnsMissingIDs(t *testing.T) {
	entries := []utils.TrashEntry{{ID: "a"}, {ID: "b"}}

	selected, missing := selectTrashByIDs(entries, []string{"b", "x", "a"})

	if !reflect.DeepEqual(selected, []utils.TrashEntry{{ID: "b"}, {ID: "a"}}) {
		t.Fatalf("selected = %+v", selected)
	}
	if !reflect.DeepEqual(missing, []string{"x"}) {
		t.Fatalf("missing = %v", missing)
	}
}

func TestUniqueTrashEntriesKeepsFirstOfEachID(t *testing.T) {
	entries := []utils.TrashEntry{{ID: "a", OriginalPath: "first"}, {ID: "b"}, {ID: "a", OriginalPath: "second"}}

	unique := uniqueTrashEntries(entries)

	if len(unique) != 2 || unique[0].OriginalPath != "first" || unique[1].ID != "b" {
		t.Fatalf("unique = %+v", unique)
	}
}
