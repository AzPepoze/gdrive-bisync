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
	account := drives.Account{ID: registry.AccountIDFor(signedIn.Email), Email: signedIn.Email}
	paths := registry.AccountPaths(account.ID)
	if err := signedIn.Save(paths.ClientFile, paths.TokenFile); err != nil {
		return drives.Account{}, err
	}
	return account, registry.SaveAccount(account)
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

func (setup setup) checkLocalPath(path string) error {
	registry, err := drives.Load(setup.locations)
	if err != nil {
		return err
	}
	return registry.CheckLocalPath(path, "")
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

// ============================
// Entry point
// ============================

// runSetupScreens adds drives. It returns the last added one, or nil when the user did not choose to start.
func runSetupScreens(locations drives.Locations) (*drives.Drive, error) {
	registry, err := drives.Load(locations)
	if err != nil {
		return nil, err
	}
	setup := setup{locations: locations}
	result, err := tui.RunSetup(context.Background(), tui.SetupActions{
		Accounts:       registry.Accounts,
		FoundClients:   foundClientFiles,
		SignIn:         setup.signIn,
		OpenLink:       desktop.Open,
		PickFolder:     pickFolder,
		CheckLocalPath: setup.checkLocalPath,
		Roots:          setup.roots,
		Folders:        setup.folders,
		Preview:        setup.preview,
		FreeName:       setup.freeName,
		AddDrive:       setup.addDrive,
		CanAutostart:   runsInstalled(),
		Autostart:      len(registry.Drives) == 0 || autostart(),
	})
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
