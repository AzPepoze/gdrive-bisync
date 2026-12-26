package drives

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gdrive-bisync/internal/config"
)

func testLocations(t *testing.T) Locations {
	t.Helper()
	folder := t.TempDir()
	return Locations{Settings: folder, Main: filepath.Join(folder, "config"), State: filepath.Join(folder, "state")}
}

func loadRegistry(t *testing.T, locations Locations) *Registry {
	t.Helper()
	registry, err := Load(locations)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func addDrive(t *testing.T, registry *Registry, name, localPath string) Drive {
	t.Helper()
	drive, err := registry.AddDrive(NewDrive{Name: name, AccountID: MainID, RemoteFolderID: "folder-id", LocalPath: localPath})
	if err != nil {
		t.Fatal(err)
	}
	return drive
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOldSetupIsTheFirstDriveWithoutMovingFiles(t *testing.T) {
	locations := testLocations(t)
	tokenFile := filepath.Join(locations.Main, "token.json")
	writeFile(t, tokenFile, "{}")
	writeFile(t, filepath.Join(locations.Main, "config.json"), `{"LOCAL_SYNC_PATH": "~/Old"}`)

	registry := loadRegistry(t, locations)
	drive, err := registry.Find("")
	if err != nil {
		t.Fatal(err)
	}
	if registry.AccountPaths(drive.AccountID).TokenFile != tokenFile {
		t.Fatalf("token file = %s, want %s", registry.AccountPaths(drive.AccountID).TokenFile, tokenFile)
	}
	if want := filepath.Join(locations.State, "runtime"); registry.DrivePaths(drive.ID).Runtime.Directory != want {
		t.Fatalf("runtime folder = %s, want %s", registry.DrivePaths(drive.ID).Runtime.Directory, want)
	}
}

func TestFreeNameAddsANumberToATakenName(t *testing.T) {
	registry := loadRegistry(t, testLocations(t))
	addDrive(t, registry, "Work", t.TempDir())
	addDrive(t, registry, "Work 2", t.TempDir())
	if got := registry.FreeName("work"); got != "work 3" {
		t.Fatalf("FreeName = %q, want %q", got, "work 3")
	}
	if got := registry.FreeName("Photos"); got != "Photos" {
		t.Fatalf("FreeName = %q, want %q", got, "Photos")
	}
}

func TestSigningInAgainKeepsTheAccount(t *testing.T) {
	registry := loadRegistry(t, testLocations(t))
	if err := registry.SaveAccount(Account{ID: "account-7", Email: "Person@example.test"}); err != nil {
		t.Fatal(err)
	}
	if got := registry.AccountIDFor("person@example.test"); got != "account-7" {
		t.Fatalf("same email got account %q", got)
	}
	if got := registry.AccountIDFor("other@example.test"); got == "account-7" {
		t.Fatal("another email got the same account")
	}
}

func TestNewComputerHasNoDrives(t *testing.T) {
	registry := loadRegistry(t, testLocations(t))
	if _, err := registry.Find(""); !errors.Is(err, ErrUnknownDrive) {
		t.Fatalf("expected no drive, got %v", err)
	}
}

func TestAddedDrivesAreSavedAndFoundByName(t *testing.T) {
	locations := testLocations(t)
	registry := loadRegistry(t, locations)
	first := addDrive(t, registry, "Work", t.TempDir())
	second := addDrive(t, registry, "Home", t.TempDir())
	if first.ID != MainID || second.ID == MainID {
		t.Fatalf("unexpected IDs %s and %s", first.ID, second.ID)
	}
	found, err := loadRegistry(t, locations).Find("home")
	if err != nil || found != second {
		t.Fatalf("found %+v (%v), want %+v", found, err, second)
	}
	if _, err := registry.AddDrive(NewDrive{Name: "work", LocalPath: t.TempDir()}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("expected a taken name, got %v", err)
	}
}

func TestOverlappingFoldersAreRefused(t *testing.T) {
	registry := loadRegistry(t, testLocations(t))
	folder := t.TempDir()
	synced := filepath.Join(folder, "Synced")
	addDrive(t, registry, "Work", synced)

	overlapping := []string{synced, folder, filepath.Join(synced, "inside"), synced + string(filepath.Separator)}
	if runtime.GOOS == "windows" {
		overlapping = append(overlapping, strings.ToUpper(synced))
	}
	for _, path := range overlapping {
		if err := registry.CheckLocalPath(path, ""); !errors.Is(err, ErrOverlap) {
			t.Errorf("%s: expected an overlap, got %v", path, err)
		}
	}
	if err := registry.CheckLocalPath(synced+"-other", ""); err != nil {
		t.Errorf("a folder that only starts with the same name must be allowed: %v", err)
	}
	if err := registry.CheckLocalPath(synced, MainID); err != nil {
		t.Errorf("a drive must not overlap with itself: %v", err)
	}
}

func TestAddingADriveForgetsOldSyncStateButKeepsFiles(t *testing.T) {
	registry := loadRegistry(t, testLocations(t))
	folder := t.TempDir()
	database := filepath.Join(folder, config.DefaultConfig.DBFileName)
	note := filepath.Join(folder, "note.txt")
	writeFile(t, database, "state of another account")
	writeFile(t, note, "mine")

	addDrive(t, registry, "Work", folder)
	if isFile(database) {
		t.Fatal("old sync state must be gone, or the first sync may delete files")
	}
	if !isFile(note) {
		t.Fatal("the user's file must stay")
	}
	backups, _ := filepath.Glob(filepath.Join(folder, ".gdrive-bisync-backups", "*.bak"))
	if len(backups) != 1 {
		t.Fatalf("expected a backup of the old state, got %v", backups)
	}
}

func TestRemovedDriveKeepsSyncedFilesAndFreesItsSettings(t *testing.T) {
	locations := testLocations(t)
	registry := loadRegistry(t, locations)
	folder := t.TempDir()
	note := filepath.Join(folder, "note.txt")
	writeFile(t, note, "mine")
	drive := addDrive(t, registry, "Work", folder)
	if err := registry.RemoveDrive(drive.ID); err != nil {
		t.Fatal(err)
	}
	if !isFile(note) || isFile(registry.DrivePaths(drive.ID).ConfigFile) {
		t.Fatal("only the settings file may be removed")
	}
	if len(loadRegistry(t, locations).Drives) != 0 {
		t.Fatal("the drive is still listed")
	}
}

func TestChangedFoldersForgetOldSyncStateAndKeepOtherSettings(t *testing.T) {
	registry := loadRegistry(t, testLocations(t))
	local := t.TempDir()
	drive := addDrive(t, registry, "Work", local)
	other := addDrive(t, registry, "Other", t.TempDir())
	settingsFile := registry.DrivePaths(drive.ID).ConfigFile
	if err := config.Update(settingsFile, map[string]any{config.KeyMaxDeletionsPerSync: 7}); err != nil {
		t.Fatal(err)
	}
	database := filepath.Join(local, config.DefaultConfig.DBFileName)
	writeFile(t, database, "old state")
	writeFile(t, filepath.Join(local, "note.txt"), "keep")

	request := NewDrive{RemoteFolderID: "new-id", RemotePath: "My Drive / New", LocalPath: local}
	if err := registry.ChangeFolders(drive.ID, request); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	if settings.RemoteFolderID != "new-id" || settings.MaxDeletionsPerSync != 7 {
		t.Fatalf("remote = %q, deletions = %d", settings.RemoteFolderID, settings.MaxDeletionsPerSync)
	}
	if isFile(database) || !isFile(filepath.Join(local, "note.txt")) {
		t.Fatal("expected the old state to be gone and the synced file to stay")
	}
	if err := registry.ChangeFolders(other.ID, request); !errors.Is(err, ErrOverlap) {
		t.Fatalf("another drive's folder was accepted: %v", err)
	}
}
