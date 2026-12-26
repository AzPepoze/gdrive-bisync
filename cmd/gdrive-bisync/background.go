package main

import (
	"context"
	"path/filepath"
	"time"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/supervisor"
	"gdrive-bisync/internal/tray"
	"gdrive-bisync/internal/update"
	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const (
	trayStateFolder = "tray"
	daemonFlag      = "--daemon"
	stopCheckDelay  = 500 * time.Millisecond
)

// ============================
// Helpers
// ============================

func trayPaths(locations drives.Locations) appstate.Paths {
	return appstate.PathsIn(filepath.Join(locations.State, trayStateFolder))
}

// startTray starts the tray unless it already runs.
func startTray(locations drives.Locations) error {
	if appstate.IsLocked(trayPaths(locations).LockFile) {
		return nil
	}
	program, err := desktop.OwnPath()
	if err != nil {
		return err
	}
	return desktop.StartDetached(program, desktop.TrayFlag)
}

func syncProcessLauncher(program string) supervisor.Launcher {
	return func(driveID string) (supervisor.Process, error) {
		process, err := desktop.StartHidden(program, daemonFlag, driveFlag, driveID)
		if err != nil {
			return nil, err
		}
		return process, nil
	}
}

func cancelOnStopRequest(ctx context.Context, cancel context.CancelFunc, stopFile string) {
	ticker := time.NewTicker(stopCheckDelay)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if appstate.ConsumeRequest(stopFile) {
				cancel()
				return
			}
		}
	}
}

// ============================
// Tray menu
// ============================

type trayMenu struct {
	locations drives.Locations
	program   string
}

func (menu trayMenu) actions(statuses func() []supervisor.DriveStatus) tray.Actions {
	return tray.Actions{
		Statuses:       statuses,
		OpenDashboard:  menu.openDashboard,
		AddDrive:       func() { menu.report("open setup", desktop.StartDetached(menu.program, addDriveFlag)) },
		SyncNow:        menu.syncNow,
		SetPaused:      menu.setPaused,
		OpenFolder:     menu.openFolder,
		Autostart:      autostart,
		SetAutostart:   func(enabled bool) { menu.report("change starting with Windows", setAutostart(enabled)) },
		OpenUpdatePage: func() { menu.report("open the download page", desktop.Open(update.ReleasePageURL)) },
	}
}

// report tells the user about a failed click, because the tray has no other place to show it.
func (menu trayMenu) report(action string, err error) {
	if err == nil {
		return
	}
	logger.Error("Tray action failed", "action", action, "error", err)
	if err := desktop.Notify(desktop.AppName, "Could not "+action+": "+err.Error()); err != nil {
		logger.Warn("Failed to show a notification", "error", err)
	}
}

// openDashboard uses another process, because closing a terminal window ends every program attached to it.
func (menu trayMenu) openDashboard(driveID string) {
	arguments := []string{}
	if driveID != "" {
		arguments = append(arguments, driveFlag, driveID)
	}
	menu.report("open the dashboard", desktop.StartDetached(menu.program, arguments...))
}

func (menu trayMenu) syncNow(driveID string) {
	menu.report("start a sync", appstate.Request(menu.locations.Drive(driveID).Runtime.SyncNowFile))
}

func (menu trayMenu) setPaused(driveID string, paused bool) {
	menu.report("change the pause", appstate.SetPaused(menu.locations.Drive(driveID).Runtime.PauseFile, paused))
}

func (menu trayMenu) openFolder(driveID string) {
	settings, err := config.Load(menu.locations.Drive(driveID).ConfigFile)
	if err == nil {
		err = desktop.Open(utils.ResolvePath(settings.LocalSyncPath))
	}
	menu.report("open the folder", err)
}

func autostart() bool {
	installation, err := desktop.DefaultInstallation()
	if err != nil {
		return false
	}
	enabled, err := installation.Autostart()
	return err == nil && enabled
}

func setAutostart(enabled bool) error {
	installation, err := desktop.DefaultInstallation()
	if err != nil {
		return err
	}
	return installation.SetAutostart(enabled)
}

// ============================
// Entry point
// ============================

// runTray syncs every drive and shows the tray icon until the user quits.
func runTray(locations drives.Locations) int {
	desktop.LeaveConsole()
	logger.Init(true)
	program, err := desktop.OwnPath()
	if err != nil {
		return failInWindow("The tray could not start", err)
	}
	paths := trayPaths(locations)
	if err := paths.EnsureDirectory(); err != nil {
		return failInWindow("The tray could not start", err)
	}
	lock, err := appstate.WaitForInstanceLock(paths.LockFile)
	if err != nil {
		logger.Info("The tray already runs", "reason", err)
		return 0
	}
	defer func() { _ = lock.Close() }()
	appstate.ConsumeRequest(paths.StopFile)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cancelOnStopRequest(ctx, cancel, paths.StopFile)

	syncing := supervisor.New(locations, syncProcessLauncher(program))
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		syncing.Run(ctx)
	}()

	menu := trayMenu{locations: locations, program: program}
	err = tray.Run(ctx, menu.actions(syncing.Statuses))
	cancel()
	<-stopped
	if err != nil {
		return failInWindow("The tray stopped", err)
	}
	return 0
}
