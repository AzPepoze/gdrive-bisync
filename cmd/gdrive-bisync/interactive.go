package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/tui"
)

const startHint = `
The drive is ready. Start syncing now:
  gdrive-bisync %s %s %q
Or keep the first drive syncing in the background:
  gdrive-bisync --install-service
`

// runDashboard opens the setup screens first when there is no drive yet or the user wants another one.
func runDashboard(locations drives.Locations, given flags) int {
	logger.SilenceConsole()
	registry, err := drives.Load(locations)
	if err != nil {
		return failInTerminal("Failed to read the list of drives", err)
	}
	driveName := given.drive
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
		driveName = added.ID
	}
	if err := startSyncing(locations); err != nil {
		return failInTerminal("Failed to start the tray", err)
	}
	return showDashboard(locations, driveName)
}

func showDashboard(locations drives.Locations, driveName string) int {
	registry, err := drives.Load(locations)
	if err != nil {
		return failInTerminal("Failed to read the list of drives", err)
	}
	current, err := openSession(registry, driveName)
	if err != nil {
		return failInTerminal("Failed to open the drive", err)
	}
	if err := tui.RunTerminal(current.runtime, current.localPath, current.tokenFile(), current.config); err != nil {
		return failInTerminal("TUI failed", err)
	}
	return 0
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
