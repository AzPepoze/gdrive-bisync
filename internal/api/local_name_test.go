package api

import (
	"runtime"
	"testing"

	"google.golang.org/api/drive/v3"
)

func TestNamesThatWindowsCannotStore(t *testing.T) {
	names := []string{"a:b.txt", `a\b.txt`, "a/b.txt", "what?", "a*", "end.", "end ", "tab\tname"}
	if runtime.GOOS == "windows" {
		names = append(names, "CON", "nul")
	}
	for _, name := range names {
		if canStoreNameOnWindows(name) {
			t.Errorf("%q must be refused", name)
		}
	}
	for _, name := range []string{"note.txt", ".hidden", "name with space.txt", "รูปภาพ.jpg", "a.b.c"} {
		if !canStoreNameOnWindows(name) {
			t.Errorf("%q must be allowed", name)
		}
	}
}

func TestDriveNameNeverLeavesTheSyncedFolder(t *testing.T) {
	names := []string{"../x", "..", "a/../../x"}
	if runtime.GOOS == "windows" {
		names = append(names, `..\x`, `a\..\..\x`)
	}
	for _, name := range names {
		if IsUsableName(name) {
			t.Errorf("%q must be refused", name)
		}
	}
}

func TestDriveFileWithAnUnstorableNameIsNotSynced(t *testing.T) {
	file := BuildDriveFile("a/b", &drive.File{Id: "id", Name: "a/b", MimeType: "text/plain"})
	if !file.Unsyncable {
		t.Fatal("expected the file to be left alone")
	}
}
