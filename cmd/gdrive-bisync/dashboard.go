package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/supervisor"
	"gdrive-bisync/internal/tui"
	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const startHint = `
The drive is ready. Start syncing now:
  gdrive-bisync %s %s %q
Or keep the first drive syncing in the background:
  gdrive-bisync --install-service
`

// ============================
// Types
// ============================

// dashboard does the work behind the dashboard. Like setup, it reads the list of drives again for each step.
type dashboard struct {
	locations drives.Locations
}

// ============================
// Drives on the dashboard
// ============================

func (dashboard dashboard) load() ([]tui.DashboardDrive, error) {
	registry, err := drives.Load(dashboard.locations)
	if err != nil {
		return nil, err
	}
	shown := make([]tui.DashboardDrive, 0, len(registry.Drives))
	for _, drive := range registry.Drives {
		if err := registry.DrivePaths(drive.ID).Runtime.EnsureDirectory(); err != nil {
			return nil, err
		}
		shown = append(shown, describeDrive(registry, drive))
	}
	return shown, nil
}

func describeDrive(registry *drives.Registry, drive drives.Drive) tui.DashboardDrive {
	paths := registry.DrivePaths(drive.ID)
	shown := tui.DashboardDrive{
		Drive:     drive,
		Email:     registry.Email(drive.AccountID),
		Paths:     paths.Runtime,
		TokenFile: registry.AccountPaths(drive.AccountID).TokenFile,
	}
	settings, err := config.Load(paths.ConfigFile)
	if err != nil {
		shown.Problem = err.Error()
		return shown
	}
	shown.Config = settings
	shown.Ignore = settings.OwnIgnore()
	shown.SyncRoot = utils.ResolvePath(settings.LocalSyncPath)
	return shown
}

func (dashboard dashboard) save(driveID string, changes map[string]any) error {
	paths := dashboard.locations.Drive(driveID)
	if err := config.Update(paths.ConfigFile, changes); err != nil {
		return err
	}
	return restartSync(paths.Runtime)
}

func restartSync(paths appstate.Paths) error {
	if err := paths.EnsureDirectory(); err != nil {
		return err
	}
	return appstate.Request(paths.RestartFile)
}

func (dashboard dashboard) rename(driveID, name string) error {
	registry, err := drives.Load(dashboard.locations)
	if err != nil {
		return err
	}
	return registry.RenameDrive(driveID, name)
}

func (dashboard dashboard) remove(driveID string) error {
	registry, err := drives.Load(dashboard.locations)
	if err != nil {
		return err
	}
	return supervisor.WhileStopped(registry.DrivePaths(driveID).Runtime, func() error {
		return registry.RemoveDrive(driveID)
	})
}

// ============================
// Setup screens for one drive
// ============================

func (dashboard dashboard) changeFolders(driveID string) error {
	registry, drive, err := dashboard.find(driveID)
	if err != nil {
		return err
	}
	setup := setup{locations: dashboard.locations}
	actions := setup.actions(registry)
	actions.Task = tui.TaskChangeFolders
	actions.Drive = drive
	actions.LocalPath = describeDrive(registry, drive).SyncRoot
	actions.CheckLocalPath = func(path string) error { return setup.checkLocalPath(path, driveID) }
	actions.ChangeFolders = func(request drives.NewDrive) error { return setup.changeFolders(driveID, request) }
	_, err = tui.RunSetup(context.Background(), actions)
	return err
}

func (dashboard dashboard) reconnect(driveID string) error {
	registry, drive, err := dashboard.find(driveID)
	if err != nil {
		return err
	}
	client, err := api.ReadClientFile(registry.AccountPaths(drive.AccountID).ClientFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Warn("The saved client file cannot be used", "error", err)
	}
	setup := setup{locations: dashboard.locations}
	actions := setup.actions(registry)
	actions.Task = tui.TaskReconnect
	actions.Drive = drive
	actions.Client = client
	actions.SignIn = func(ctx context.Context, client api.ClientFile, showURL func(string)) (drives.Account, error) {
		return setup.signInAgain(ctx, client, showURL, drive.AccountID)
	}
	_, err = tui.RunSetup(context.Background(), actions)
	return err
}

func (dashboard dashboard) find(driveID string) (*drives.Registry, drives.Drive, error) {
	registry, err := drives.Load(dashboard.locations)
	if err != nil {
		return nil, drives.Drive{}, err
	}
	drive, err := registry.Find(driveID)
	return registry, drive, err
}

// ============================
// Entry point
// ============================

// runDashboard opens the setup screens first when there is no drive yet or the user wants another one.
func runDashboard(locations drives.Locations, given flags) int {
	logger.SilenceConsole()
	registry, err := drives.Load(locations)
	if err != nil {
		return failInTerminal("Failed to read the list of drives", err)
	}
	start := tui.DashboardStart{}
	if given.addDrive || len(registry.Drives) == 0 {
		added, err := runSetupScreens(locations)
		if err != nil {
			return failInTerminal("Setup failed", err)
		}
		if added == nil {
			return 0
		}
		if !desktop.Supported {
			fmt.Printf(startHint, daemonFlag, driveFlag, added.Name)
			return 0
		}
		start.DriveID = added.ID
	} else {
		drive, err := registry.Find(given.drive)
		if err != nil {
			return failInTerminal("Failed to open the drive", err)
		}
		start.DriveID = drive.ID
	}
	if err := startSyncing(locations); err != nil {
		return failInTerminal("Failed to start the tray", err)
	}
	return showDashboard(locations, start)
}

// showDashboard goes on until the user quits. The setup screens replace the dashboard while they are open.
func showDashboard(locations drives.Locations, start tui.DashboardStart) int {
	dashboard := dashboard{locations: locations}
	actions := tui.DashboardActions{
		Load:         dashboard.load,
		Save:         dashboard.save,
		Rename:       dashboard.rename,
		Remove:       dashboard.remove,
		CanAutostart: runsInstalled(),
		Autostart:    autostart,
		SetAutostart: setAutostart,
	}
	for {
		result, err := tui.RunDashboard(context.Background(), actions, start)
		if err != nil {
			return failInTerminal("The dashboard failed", err)
		}
		if result.Request == tui.RequestQuit {
			return 0
		}
		start = tui.DashboardStart{DriveID: result.DriveID, Settings: true}
		if err := dashboard.answer(result, &start); err != nil {
			return failInTerminal("Setup failed", err)
		}
	}
}

func (dashboard dashboard) answer(result tui.DashboardResult, next *tui.DashboardStart) error {
	switch result.Request {
	case tui.RequestChangeFolders:
		return dashboard.changeFolders(result.DriveID)
	case tui.RequestReconnect:
		return dashboard.reconnect(result.DriveID)
	}
	added, err := runSetupScreens(dashboard.locations)
	if added != nil {
		*next = tui.DashboardStart{DriveID: added.ID}
	}
	return err
}

// startSyncing leaves other systems alone: there a service or a terminal keeps the sync running.
func startSyncing(locations drives.Locations) error {
	if !desktop.Supported {
		return nil
	}
	return startTray(locations)
}

// failInTerminal also writes the log file, because the terminal window closes right after.
func failInTerminal(message string, err error) int {
	logger.Init(true)
	return fail(message, err)
}
