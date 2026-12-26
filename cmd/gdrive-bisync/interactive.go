package main

import (
	"context"
	"errors"
	"fmt"
	"os"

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
	client, err := api.ReadClientFile(paths.ClientFile)
	if errors.Is(err, os.ErrNotExist) {
		logger.Error(fmt.Sprintf("Error: '%s' not found.", paths.ClientFile))
		printClientSetup(paths.ClientFile)
		return 1
	}
	if err != nil {
		return fail("Setup failed", err)
	}
	signedIn, err := api.SignIn(context.Background(), client, printSignInURL)
	if err != nil {
		return fail("Setup failed", err)
	}
	if err := signedIn.Save(paths.ClientFile, paths.TokenFile); err != nil {
		return fail("Setup failed", err)
	}
	if err := registry.SaveAccount(drives.Account{ID: drives.MainID, Email: signedIn.Email}); err != nil {
		return fail("Setup failed", err)
	}
	if err := registry.AddMainDrive(); err != nil {
		return fail("Setup failed", err)
	}
	logger.Info("Setup complete. You can now run the application without flags.")
	return 0
}

func printSignInURL(url string) {
	fmt.Printf("\nOpening browser for authentication...\nIf it doesn't open, visit this link manually:\n%v\n\n", url)
}

func printClientSetup(clientPath string) {
	fmt.Printf(`
1. Go to the Google Cloud Console: https://console.cloud.google.com/
2. Create a new project or select an existing one.
3. In the library, search for and enable the "Google Drive API".
4. Go to "Credentials" -> "Create Credentials" -> "OAuth client ID".
5. Select "Desktop app" as the application type.
6. Download the JSON file provided after creation.
7. IMPORTANT: Save the downloaded file as:
   %s
`, clientPath)
}
