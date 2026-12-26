package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/supervisor"
	"gdrive-bisync/internal/update"
)

// ============================
// Config
// ============================

const (
	dashboardFlag    = "--tui"
	addDriveFlag     = "--add-drive"
	driveFlag        = "--drive"
	uninstallTitle   = "Uninstall gdrive-bisync"
	uninstallMessage = "Remove gdrive-bisync from this computer?\n\nYour synced files stay where they are, here and on Google Drive. Your settings are kept too, in case you install it again."
)

var errStillRunning = errors.New("the running copy did not stop. Choose Quit in its tray menu, then try again")

// ============================
// Install
// ============================

// installedProgram returns the installed copy of this program. It installs this file first, unless a newer one is there.
func installedProgram(locations drives.Locations) (string, error) {
	program, err := desktop.OwnPath()
	if err != nil {
		return "", err
	}
	installation, err := desktop.DefaultInstallation()
	if err != nil {
		return "", err
	}
	if installation.Holds(program) || update.Newer(installation.Version(), update.Version) {
		return installation.Program(), nil
	}
	if !supervisor.StopRunning(trayPaths(locations)) {
		return "", errStillRunning
	}
	return installation.Program(), installation.Install(program, update.Version)
}

func runsInstalled() bool {
	program, programErr := desktop.OwnPath()
	installation, installationErr := desktop.DefaultInstallation()
	return programErr == nil && installationErr == nil && installation.Holds(program)
}

// ============================
// Terminal window
// ============================

func windowArguments(given flags) []string {
	arguments := []string{dashboardFlag}
	if given.addDrive {
		arguments = append(arguments, addDriveFlag)
	}
	if given.drive != "" {
		arguments = append(arguments, driveFlag, given.drive)
	}
	return arguments
}

// openWindow reuses the console that older Windows versions always give, or else opens a terminal window.
func openWindow(program string, arguments []string) (int, error) {
	if !desktop.HasConsole() {
		return desktop.RunInNewConsole(program, arguments...)
	}
	command := exec.Command(program, arguments...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := command.Run()
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		return ended.ExitCode(), nil
	}
	return 0, err
}

// failInWindow shows the problem in a message box, because there is no terminal to print it in.
func failInWindow(message string, err error) int {
	logger.Init(true)
	code := fail(message, err)
	desktop.ShowError(desktop.AppName, fmt.Sprintf("%s.\n\n%v", message, err))
	return code
}

// ============================
// Entry points
// ============================

// openFromDesktop runs when the user opens the program itself instead of typing a command.
func openFromDesktop(locations drives.Locations, given flags) int {
	program, err := installedProgram(locations)
	if err != nil {
		return failInWindow("The program could not be installed", err)
	}
	code, err := openWindow(program, windowArguments(given))
	if err != nil {
		return failInWindow("The terminal window could not be opened", err)
	}
	if code != 0 {
		return failInWindow("The program stopped because of a problem", fmt.Errorf("details are in %s", logger.GetLogDir()))
	}
	return 0
}

func runUninstall(locations drives.Locations) int {
	if !desktop.Confirm(uninstallTitle, uninstallMessage) {
		return 0
	}
	if !supervisor.StopRunning(trayPaths(locations)) {
		return failInWindow("The program could not be removed", errStillRunning)
	}
	installation, err := desktop.DefaultInstallation()
	if err != nil {
		return failInWindow("The program could not be removed", err)
	}
	if err := installation.Uninstall(); err != nil {
		return failInWindow("The program could not be removed", err)
	}
	return 0
}
