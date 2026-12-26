package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/drives"
)

// ============================
// Helpers
// ============================

func testDrive(t *testing.T, id, name string) DashboardDrive {
	t.Helper()
	settings := config.DefaultConfig
	return DashboardDrive{
		Drive:    drives.Drive{ID: id, Name: name, AccountID: testAccountID},
		Email:    testAccountMail,
		Paths:    appstate.Paths{Directory: t.TempDir()},
		SyncRoot: t.TempDir(),
		Config:   &settings,
	}
}

func newDrivesModel(list ...DashboardDrive) Model {
	return newModel().useDrives(list, 0)
}

func sendKey(model Model, key tea.KeyMsg) (Model, tea.Cmd) {
	updated, cmd := model.Update(key)
	return updated.(Model), cmd
}

func sendRunes(model Model, text string) Model {
	for _, char := range text {
		model, _ = sendKey(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{char}})
	}
	return model
}

func sendText(model Model, text string) (Model, tea.Cmd) {
	return sendKey(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
}

func pressBracket(model Model, bracket string) Model {
	model, _ = sendText(model, bracket)
	return model
}

func shownID(model Model) string {
	return model.shownDrive().Drive.ID
}

// ============================
// Tests
// ============================

func TestBracketKeysWrapAroundAndResetMarks(t *testing.T) {
	model := newDrivesModel(testDrive(t, "a", "Alpha"), testDrive(t, "b", "Beta"), testDrive(t, "c", "Gamma"))
	model.marks["x"] = true

	model = pressBracket(model, "]")
	if shownID(model) != "b" || len(model.marks) != 0 {
		t.Fatalf("after ] shown %q with marks %v", shownID(model), model.marks)
	}
	model = pressBracket(model, "]")
	model = pressBracket(model, "]")
	if shownID(model) != "a" {
		t.Fatalf("] past the last drive shows %q, want the first", shownID(model))
	}
	model = pressBracket(model, "[")
	if shownID(model) != "c" {
		t.Fatalf("[ before the first drive shows %q, want the last", shownID(model))
	}
}

func TestOneDriveIgnoresBrackets(t *testing.T) {
	model := pressBracket(newDrivesModel(testDrive(t, "a", "Alpha")), "]")
	if shownID(model) != "a" {
		t.Fatalf("shown %q", shownID(model))
	}
}

func TestRemovedCurrentDriveFallsBackToFirst(t *testing.T) {
	alpha, beta, gamma := testDrive(t, "a", "Alpha"), testDrive(t, "b", "Beta"), testDrive(t, "c", "Gamma")
	model := pressBracket(newDrivesModel(alpha, beta, gamma), "]")
	updated, _ := model.Update(drivesLoadedMsg{drives: []DashboardDrive{alpha, gamma}})
	if shownID(updated.(Model)) != "a" {
		t.Fatalf("shown %q after the shown drive was removed, want the first", shownID(updated.(Model)))
	}
}

func TestShownDriveIsKeptByIDAfterReload(t *testing.T) {
	alpha, beta, gamma := testDrive(t, "a", "Alpha"), testDrive(t, "b", "Beta"), testDrive(t, "c", "Gamma")
	model := pressBracket(newDrivesModel(alpha, beta, gamma), "]")
	updated, _ := model.Update(drivesLoadedMsg{drives: []DashboardDrive{alpha, gamma, beta}})
	shown := updated.(Model)
	if shownID(shown) != "b" || shown.driveIndex != 2 {
		t.Fatalf("shown %q at %d, want b at 2", shownID(shown), shown.driveIndex)
	}
}

func TestDigitsOpenPagesIncludingEight(t *testing.T) {
	model := newDrivesModel(testDrive(t, "a", "Alpha"))
	for digit := '1'; digit <= '8'; digit++ {
		model, _ = sendText(model, string(digit))
		if model.page != int(digit-'1') {
			t.Fatalf("digit %c opened page %d, want %d", digit, model.page, digit-'1')
		}
	}
	if model.page != pageHelp {
		t.Fatalf("digit 8 did not open help")
	}
}

func TestOpenQuestionClosesWhenItsDriveDisappears(t *testing.T) {
	alpha, beta := testDrive(t, "a", "Alpha"), testDrive(t, "b", "Beta")
	model := pressBracket(newDrivesModel(alpha, beta), "]")
	model.page = pageSettings
	model.settings.mode = settingsRemoveMode
	updated, _ := model.Update(drivesLoadedMsg{drives: []DashboardDrive{alpha}})
	shown := updated.(Model)
	if shownID(shown) != "a" || shown.settings.mode != settingsRowsMode {
		t.Fatalf("shown %q in mode %d; the question about b must not ask about a", shownID(shown), shown.settings.mode)
	}
}

func TestIntervalTextShowsShortIntervalsInSeconds(t *testing.T) {
	for milliseconds, want := range map[int]string{30000: "30 seconds", 60000: "1 minute", 300000: "5 minutes"} {
		if got := intervalText(milliseconds); got != want {
			t.Errorf("intervalText(%d) = %q, want %q", milliseconds, got, want)
		}
	}
}
