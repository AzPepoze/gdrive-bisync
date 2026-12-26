package main

import (
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
)

func openFromDesktop(drives.Locations) int {
	program, err := desktop.OwnPath()
	if err != nil {
		return fail("Failed to find the program", err)
	}
	if desktop.HasConsole() {
		return fail("Open a terminal and run the program there", desktop.ErrUnsupported)
	}
	if err := desktop.RunInNewConsole(program); err != nil {
		return fail("Failed to open a terminal window", err)
	}
	return 0
}

func runTray(drives.Locations) int {
	return fail("The tray is not available yet", desktop.ErrUnsupported)
}
