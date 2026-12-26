package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/daemon"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/supervisor"
	"gdrive-bisync/internal/tui"
)

// ============================
// Config
// ============================

const (
	clientFilePattern = "client_secret*.json"
	pickFolderTitle   = "Choose the folder to sync"
)

var errTypeFolder = errors.New("type the whole path of the folder, then press enter")

// ============================
// Helpers
// ============================

// setup does the work behind the setup screens. It reads the list of drives again for each step,
// because another window may have changed it.
type setup struct {
	locations drives.Locations
}

func foundClientFiles() []string {
	folder, err := desktop.DownloadsFolder()
	if err != nil {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(folder, clientFilePattern))
	return files
}

func pickFolder() (string, error) {
	folder, err := desktop.PickFolder(pickFolderTitle, "")
	if errors.Is(err, desktop.ErrUnsupported) {
		return "", errTypeFolder
	}
	return folder, err
}

// signIn connects a new account, or renews the one that has the same email address.
func (setup setup) signIn(ctx context.Context, client api.ClientFile, showURL func(string)) (drives.Account, error) {
	signedIn, err := api.SignIn(ctx, client, showURL)
	if err != nil {
		return drives.Account{}, err
	}
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return drives.Account{}, err
	}
	return saveSignIn(registry, registry.AccountIDFor(signedIn.Email), signedIn)
}

// signInAgain only accepts the account that the drive already uses: in another one every file would look deleted.
func (setup setup) signInAgain(ctx context.Context, client api.ClientFile, showURL func(string), accountID string) (drives.Account, error) {
	signedIn, err := api.SignIn(ctx, client, showURL)
	if err != nil {
		return drives.Account{}, err
	}
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return drives.Account{}, err
	}
	expected := registry.Email(accountID)
	if expected != "" && !strings.EqualFold(expected, signedIn.Email) {
		return drives.Account{}, fmt.Errorf("you signed in as %s, but this drive belongs to %s", signedIn.Email, expected)
	}
	forget := expected == "" // Without a saved address it may be another account.
	var account drives.Account
	err = whileAccountStopped(registry, accountID, forget, func() error {
		account, err = saveSignIn(registry, accountID, signedIn)
		return err
	})
	return account, err
}

func saveSignIn(registry *drives.Registry, accountID string, signedIn *api.SignedIn) (drives.Account, error) {
	account := drives.Account{ID: accountID, Email: signedIn.Email}
	paths := registry.AccountPaths(accountID)
	if err := signedIn.Save(paths.ClientFile, paths.TokenFile); err != nil {
		return drives.Account{}, err
	}
	return account, registry.SaveAccount(account)
}

// whileAccountStopped runs work while no drive of the account syncs. It can forget their sync state, which makes
// the next sync compare both sides again and delete nothing.
func whileAccountStopped(registry *drives.Registry, accountID string, forget bool, work func() error) error {
	for _, drive := range registry.Drives {
		if drive.AccountID != accountID {
			continue
		}
		inner, folder := work, describeDrive(registry, drive).SyncRoot
		runtime := registry.DrivePaths(drive.ID).Runtime
		work = func() error {
			return supervisor.WhileStopped(runtime, func() error {
				if forget && folder != "" {
					if err := drives.ForgetSyncState(folder); err != nil {
						return err
					}
				}
				return inner()
			})
		}
	}
	return work()
}
func (setup setup) roots(ctx context.Context, accountID string) ([]api.Folder, error) {
	drive, err := api.Connect(ctx, setup.locations.Account(accountID).TokenFile)
	if err != nil {
		return nil, err
	}
	myDrive, err := drive.MyDrive(ctx)
	if err != nil {
		return nil, err
	}
	sharedDrives, err := drive.SharedDrives(ctx)
	if err != nil {
		return nil, err
	}
	return append([]api.Folder{myDrive}, sharedDrives...), nil
}

func (setup setup) folders(ctx context.Context, accountID, parentID string) ([]api.Folder, error) {
	drive, err := api.Connect(ctx, setup.locations.Account(accountID).TokenFile)
	if err != nil {
		return nil, err
	}
	return drive.Folders(ctx, parentID)
}

func (setup setup) preview(ctx context.Context, request drives.NewDrive) (daemon.Plan, error) {
	settings, err := config.NewForFolders(request.LocalPath, request.RemoteFolderID)
	if err != nil {
		return daemon.Plan{}, err
	}
	return daemon.PreviewFirstSync(ctx, setup.locations.Account(request.AccountID).TokenFile, settings)
}

func (setup setup) checkLocalPath(path, ownID string) error {
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return err
	}
	return registry.CheckLocalPath(path, ownID)
}

func (setup setup) freeName(wanted string) string {
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return wanted
	}
	return registry.FreeName(strings.TrimSpace(wanted))
}

func (setup setup) addDrive(request drives.NewDrive) (drives.Drive, error) {
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return drives.Drive{}, err
	}
	return registry.AddDrive(request)
}

func (setup setup) changeFolders(driveID string, request drives.NewDrive) error {
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return err
	}
	return supervisor.WhileStopped(registry.DrivePaths(driveID).Runtime, func() error {
		return registry.ChangeFolders(driveID, request)
	})
}

func (setup setup) actions(registry *drives.Registry) tui.SetupActions {
	return tui.SetupActions{
		Accounts:       registry.Accounts,
		FoundClients:   foundClientFiles,
		SignIn:         setup.signIn,
		OpenLink:       desktop.Open,
		PickFolder:     pickFolder,
		CheckLocalPath: func(path string) error { return setup.checkLocalPath(path, "") },
		Roots:          setup.roots,
		Folders:        setup.folders,
		Preview:        setup.preview,
		FreeName:       setup.freeName,
		AddDrive:       setup.addDrive,
		CanAutostart:   runsInstalled(),
		Autostart:      len(registry.Drives) == 0 || autostart(),
	}
}

// ============================
// Entry point
// ============================

// runSetupScreens adds drives. It returns the last added one, or nil when the user did not choose to start.
func runSetupScreens(locations drives.Locations) (*drives.Drive, error) {
	registry, err := drives.Load(locations)
	if err != nil {
		return nil, err
	}
	result, err := tui.RunSetup(context.Background(), setup{locations: locations}.actions(registry))
	if err != nil || !result.Finished {
		return nil, err
	}
	if runsInstalled() {
		if err := setAutostart(result.Autostart); err != nil {
			return nil, fmt.Errorf("start with Windows: %w", err)
		}
	}
	return &result.Added[len(result.Added)-1], nil
}
