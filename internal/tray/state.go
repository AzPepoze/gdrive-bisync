// Package tray shows the state of every drive in a tray icon and menu.
// It only shows state and calls the functions it is given.
package tray

import (
	"fmt"
	"strings"
	"unicode"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/supervisor"
)

// ============================
// Config
// ============================

const (
	problemTextLimit = 60
	tooltipLimit     = 120
	zeroWidthJoiner  = '\u200D'
	ellipsis         = "…"
)

// ============================
// Types
// ============================

// mood is the state shown by the icon, from best to worst.
type mood int

const (
	moodIdle mood = iota
	moodPaused
	moodSyncing
	moodProblem
)

// Actions are the calls the tray makes; the tray holds no sync logic itself.
type Actions struct {
	Statuses       func() []supervisor.DriveStatus
	OpenDashboard  func(driveID string) // "" opens the first drive
	AddDrive       func()
	SyncNow        func(driveID string)
	SetPaused      func(driveID string, paused bool)
	OpenFolder     func(driveID string)
	Autostart      func() bool
	SetAutostart   func(enabled bool)
	OpenUpdatePage func()
}

// ============================
// Main logic
// ============================

func moodOf(status appstate.Status) mood {
	if isProblemState(status.State) {
		return moodProblem
	}
	if status.Paused {
		return moodPaused
	}
	switch status.State {
	case appstate.StateSyncing, appstate.StateStarting:
		return moodSyncing
	case appstate.StateIdle:
		return moodIdle
	}
	return moodProblem
}

func worstMood(statuses []supervisor.DriveStatus) mood {
	worst := moodIdle
	for _, drive := range statuses {
		worst = max(worst, moodOf(drive.Status))
	}
	return worst
}

func describe(status appstate.Status) string {
	switch {
	case status.State == appstate.StateError:
		return "Problem: " + cut(status.LastError, problemTextLimit)
	case status.State == appstate.StateUpdateRequired:
		return "Needs an update"
	case status.Paused:
		return "Paused"
	}
	return describeState(status)
}

func describeState(status appstate.Status) string {
	switch status.State {
	case appstate.StateIdle:
		return "Up to date"
	case appstate.StateSyncing:
		return describeSyncing(status)
	case appstate.StateStarting:
		return "Starting"
	}
	return "Stopped"
}

func describeSyncing(status appstate.Status) string {
	if status.TaskCount == 0 {
		return "Syncing"
	}
	return fmt.Sprintf("Syncing %d of %d", status.CompletedTasks, status.TaskCount)
}

func driveTitle(drive supervisor.DriveStatus) string {
	return drive.Drive.Name + " — " + describe(drive.Status)
}

func tooltip(statuses []supervisor.DriveStatus) string {
	if len(statuses) == 0 {
		return desktop.AppName + ": no drive set up yet"
	}
	lines := []string{desktop.AppName}
	for _, drive := range statuses {
		lines = append(lines, drive.Drive.Name+": "+describe(drive.Status))
	}
	return cut(strings.Join(lines, "\n"), tooltipLimit)
}

func updateMessage(statuses []supervisor.DriveStatus) string {
	for _, drive := range statuses {
		if drive.Status.UpdateMessage != "" {
			return drive.Status.UpdateMessage
		}
	}
	return ""
}

// ============================
// Helpers
// ============================

func isProblemState(state string) bool {
	return state == appstate.StateError || state == appstate.StateUpdateRequired
}

// cut keeps at most limit runes, ending with an ellipsis when it cuts.
func cut(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	keep := limit - 1
	for keep > 0 && isCombining(runes[keep]) {
		keep--
	}
	return string(runes[:keep]) + ellipsis
}

// Thai vowels and tone marks belong to the letter before them, so a cut must not separate them.
func isCombining(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Mc, unicode.Me) || r == zeroWidthJoiner
}
