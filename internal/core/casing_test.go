package core

import (
	"os"
	"path/filepath"
	"testing"
)

// These tests describe a computer that ignores case, so they need such a disk.
func newCaseBench(t *testing.T) *syncBench {
	t.Helper()
	b := newSyncBench(t)
	b.write("Probe", "x")
	_, err := os.Stat(filepath.Join(b.root, "pROBE"))
	if removeErr := os.Remove(filepath.Join(b.root, "Probe")); removeErr != nil {
		t.Fatal(removeErr)
	}
	if err != nil {
		t.Skip("this disk tells upper and lower case apart")
	}
	return b
}

func (b *syncBench) syncSeveralTimes() {
	b.t.Helper()
	for range 4 {
		b.sync()
	}
}

func TestDriveFilesThatDifferOnlyInCaseBothStayOnDrive(t *testing.T) {
	b := newCaseBench(t)
	b.drive.add(memoryRootID, "Note.txt", "first", "text/plain")
	b.drive.add(memoryRootID, "note.txt", "second", "text/plain")
	b.syncSeveralTimes()
	b.assertDrive("Note.txt", "first")
	b.assertDrive("note.txt", "second")
	b.assertLocal("Note.txt", "first")
}

func TestDriveFoldersThatDifferOnlyInCaseBothStayOnDrive(t *testing.T) {
	b := newCaseBench(t)
	upper := b.drive.add(memoryRootID, "Photos", "", folderMime)
	lower := b.drive.add(memoryRootID, "photos", "", folderMime)
	b.drive.add(upper, "a.jpg", "a", "image/jpeg")
	b.drive.add(lower, "b.jpg", "b", "image/jpeg")
	b.syncSeveralTimes()
	b.assertDrive("Photos/a.jpg", "a")
	b.assertDrive("photos/b.jpg", "b")
	b.assertLocal("Photos/a.jpg", "a")
}

func TestLocalFolderInOtherCaseIsTheSameFolder(t *testing.T) {
	b := newCaseBench(t)
	folder := b.drive.add(memoryRootID, "photos", "", folderMime)
	b.drive.add(folder, "drive.jpg", "from drive", "image/jpeg")
	b.write("Photos/local.jpg", "from computer")
	b.syncSeveralTimes()
	b.assertDrive("photos/drive.jpg", "from drive")
	b.assertDrive("photos/local.jpg", "from computer")
	b.assertLocal("Photos/drive.jpg", "from drive")
	b.assertNotOnDrive("Photos/local.jpg")
}

func TestRenamingOnlyTheCaseLosesNothing(t *testing.T) {
	b := newCaseBench(t)
	b.write("work/plan.txt", "plan")
	b.sync()
	if err := os.Rename(filepath.Join(b.root, "work"), filepath.Join(b.root, "WORK")); err != nil {
		t.Fatal(err)
	}
	b.syncSeveralTimes()
	b.assertDrive("work/plan.txt", "plan")

	b.drive.edit(b.driveID("work"), func(file *memoryFile) { file.name = "Work" })
	b.syncSeveralTimes()
	b.assertDrive("Work/plan.txt", "plan")
	b.assertLocal("work/plan.txt", "plan")
	assertPathMissing(t, b.root, ".trash")
}

func TestDeletionOnDriveIsFollowedInOtherCase(t *testing.T) {
	b := newCaseBench(t)
	folder := b.drive.add(memoryRootID, "photos", "", folderMime)
	b.drive.add(folder, "a.jpg", "a", "image/jpeg")
	b.write("Photos/a.jpg", "a")
	b.sync()
	b.drive.edit(folder, func(file *memoryFile) { file.trashed = true })
	b.syncSeveralTimes()
	assertPathMissing(t, b.root, "Photos/a.jpg")
	b.assertNotOnDrive("Photos/a.jpg")
}
