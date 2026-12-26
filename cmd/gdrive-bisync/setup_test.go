package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/drives"
)

func testRegistry(t *testing.T) *drives.Registry {
	t.Helper()
	folder := t.TempDir()
	locations := drives.Locations{
		Settings: folder,
		Main:     filepath.Join(folder, "config"),
		State:    filepath.Join(folder, "state"),
	}
	registry, err := drives.Load(locations)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func addTestDrive(t *testing.T, registry *drives.Registry, name, accountID string) (runtime appstate.Paths, database string) {
	t.Helper()
	local := t.TempDir()
	drive, err := registry.AddDrive(drives.NewDrive{Name: name, AccountID: accountID, RemoteFolderID: "folder", LocalPath: local})
	if err != nil {
		t.Fatal(err)
	}
	database = filepath.Join(local, config.DefaultConfig.DBFileName)
	if err := os.WriteFile(database, []byte("state"), 0o600); err != nil {
		t.Fatal(err)
	}
	return registry.DrivePaths(drive.ID).Runtime, database
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestSigningInAgainStopsEveryDriveOfTheAccount(t *testing.T) {
	registry := testRegistry(t)
	firstRuntime, first := addTestDrive(t, registry, "First", "account-1")
	secondRuntime, second := addTestDrive(t, registry, "Second", "account-1")
	otherRuntime, other := addTestDrive(t, registry, "Other", "account-2")

	calls := 0
	err := whileAccountStopped(registry, "account-1", true, func() error {
		calls++
		if !appstate.IsLocked(firstRuntime.LockFile) || !appstate.IsLocked(secondRuntime.LockFile) {
			t.Error("a drive of the account could sync during the sign-in")
		}
		if appstate.IsLocked(otherRuntime.LockFile) {
			t.Error("a drive of another account was stopped")
		}
		return nil
	})
	if err != nil || calls != 1 {
		t.Fatalf("calls = %d, error = %v", calls, err)
	}
	if exists(first) || exists(second) || !exists(other) {
		t.Fatalf("state left: first %v, second %v, other %v", exists(first), exists(second), exists(other))
	}
}

func TestSigningInAgainKeepsTheStateOfAKnownAccount(t *testing.T) {
	registry := testRegistry(t)
	runtime, database := addTestDrive(t, registry, "First", "account-1")
	failure := errors.New("sign-in failed")
	if err := whileAccountStopped(registry, "account-1", false, func() error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("error = %v", err)
	}
	if !exists(database) || appstate.IsLocked(runtime.LockFile) {
		t.Fatal("expected the state to stay and the drive to be free to sync again")
	}
}

func TestDashboardShowsOnlyTheUsersIgnorePatterns(t *testing.T) {
	registry := testRegistry(t)
	addTestDrive(t, registry, "First", "account-1")
	drive := registry.Drives[0]
	patterns := []string{config.IgnorePattern("*.tmp"), "^kept$"}
	if err := config.Update(registry.DrivePaths(drive.ID).ConfigFile, map[string]any{config.KeyIgnore: patterns}); err != nil {
		t.Fatal(err)
	}
	if got := describeDrive(registry, drive).Ignore; !slices.Equal(got, patterns) {
		t.Fatalf("ignore = %q, want %q", got, patterns)
	}
}
