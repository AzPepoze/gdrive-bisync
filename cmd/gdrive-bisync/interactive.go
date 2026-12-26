package main

import (
	"context"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/supervisor"
	"gdrive-bisync/internal/tui"
)

func runDashboard(locations drives.Locations, driveName string) int {
	registry, err := drives.Load(locations)
	if err != nil {
		return fail("Failed to read the list of drives", err)
	}
	current, err := openSession(registry, driveName)
	if err != nil {
		logger.Error("Failed to open the drive", "error", err)
		return supervisor.ExitNeedsUser
	}
	logger.SilenceConsole()
	if err := tui.RunTerminal(current.runtime, current.localPath, current.tokenFile(), current.config); err != nil {
		logger.Init(false)
		return fail("TUI failed", err)
	}
	return 0
}

func runSetup(registry *drives.Registry) int {
	logger.Init(true)
	paths := registry.AccountPaths(drives.MainID)
	if err := api.SetupAuthentication(context.Background(), paths.ClientFile, paths.TokenFile); err != nil {
		return fail("Setup failed", err)
	}
	logger.Info("Setup complete. You can now run the application without flags.")
	return 0
}
