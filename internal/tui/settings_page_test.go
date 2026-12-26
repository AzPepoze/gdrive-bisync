package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/config"
)

// ============================
// Fakes
// ============================

var errSaveFailed = errors.New("the settings file is locked")

type saveCall struct {
	driveID string
	changes map[string]any
}

type fakeSettings struct {
	saves      []saveCall
	renames    []string
	removes    []string
	autostarts []bool
	autostart  bool
	failSave   bool
}

func newFakeSettings() (*fakeSettings, DashboardActions) {
	fake := &fakeSettings{autostart: true}
	actions := DashboardActions{
		Load: func() ([]DashboardDrive, error) { return nil, nil },
		Save: func(driveID string, changes map[string]any) error {
			fake.saves = append(fake.saves, saveCall{driveID: driveID, changes: changes})
			if fake.failSave {
				return errSaveFailed
			}
			return nil
		},
		Rename: func(driveID, name string) error {
			fake.renames = append(fake.renames, driveID+"="+name)
			return nil
		},
		Remove: func(driveID string) error {
			fake.removes = append(fake.removes, driveID)
			return nil
		},
		CanAutostart: true,
		Autostart:    func() bool { return fake.autostart },
		SetAutostart: func(enabled bool) error {
			fake.autostarts = append(fake.autostarts, enabled)
			return nil
		},
	}
	return fake, actions
}

// ============================
// Helpers
// ============================

func newSettingsModel(list []DashboardDrive, actions DashboardActions) Model {
	model := newModel()
	model.actions = actions
	model.page = pageSettings
	return model.useDrives(list, 0)
}

func settleSettings(model Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return model
	}
	updated, _ := model.Update(cmd())
	return updated.(Model)
}

func selectRow(model Model, label string) Model {
	model.settings.rows.cursor = 0
	for index, info := range model.visibleSettings() {
		if info.label != label {
			continue
		}
		for step := 0; step < index; step++ {
			model, _ = sendKey(model, tea.KeyMsg{Type: tea.KeyDown})
		}
		return model
	}
	panic("no settings row " + label)
}

func enterOn(model Model) (Model, tea.Cmd) {
	return sendKey(model, tea.KeyMsg{Type: tea.KeyEnter})
}

func editRow(model Model, label, text string) Model {
	model = selectRow(model, label)
	model, _ = enterOn(model)
	for range len(model.settings.input.value) {
		model, _ = sendKey(model, tea.KeyMsg{Type: tea.KeyBackspace})
	}
	model = sendRunes(model, text)
	model, cmd := enterOn(model)
	return settleSettings(model, cmd)
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// ============================
// Tests
// ============================

func TestRowsSaveOneKeyWithItsType(t *testing.T) {
	cases := []struct {
		name, row, text, key string
		want                 any
	}{
		{"interval", "Check for changes every", "5", config.KeyPeriodicSyncIntervalMs, 5 * msPerMinute},
		{"deletion count", "Stop when deleting over", "7", config.KeyMaxDeletionsPerSync, 7},
		{"deletion percent", "or more than", "2.5", config.KeyMaxDeletionPercent, 2.5},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake, actions := newFakeSettings()
			model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
			editRow(model, testCase.row, testCase.text)
			if len(fake.saves) != 1 {
				t.Fatalf("saves %d, want 1", len(fake.saves))
			}
			want := map[string]any{testCase.key: testCase.want}
			if !reflect.DeepEqual(fake.saves[0].changes, want) || fake.saves[0].driveID != "drive-1" {
				t.Fatalf("saved %+v, want %+v", fake.saves[0], want)
			}
		})
	}
}

func TestNameEditRenamesTheDrive(t *testing.T) {
	fake, actions := newFakeSettings()
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
	editRow(model, "Name", "Pictures")
	if len(fake.renames) != 1 || fake.renames[0] != "drive-1=Pictures" {
		t.Fatalf("renames %v", fake.renames)
	}
}

func TestToggleRowsFlipTheirValue(t *testing.T) {
	fake, actions := newFakeSettings()
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
	model = selectRow(model, "Notifications")
	model, cmd := enterOn(model)
	model = settleSettings(model, cmd)
	if want := map[string]any{config.KeyDesktopNotifications: false}; len(fake.saves) != 1 || !reflect.DeepEqual(fake.saves[0].changes, want) {
		t.Fatalf("saves %+v, want %+v", fake.saves, want)
	}

	model = selectRow(model, "Start with Windows")
	model, cmd = enterOn(model)
	model = settleSettings(model, cmd)
	if len(fake.autostarts) != 1 || fake.autostarts[0] != false {
		t.Fatalf("autostart calls %v, want [false]", fake.autostarts)
	}
}

func TestBadNumbersKeepEditingAndSaveNothing(t *testing.T) {
	cases := []struct{ row, text string }{
		{"Check for changes every", "0"},
		{"Check for changes every", "1441"},
		{"Check for changes every", "1.5"},
		{"Stop when deleting over", "-1"},
		{"Stop when deleting over", "1.5"},
		{"or more than", "101"},
		{"or more than", "NaN"},
		{"or more than", "abc"},
	}
	for _, testCase := range cases {
		fake, actions := newFakeSettings()
		model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
		model = editRow(model, testCase.row, testCase.text)
		if model.settings.mode != settingsEditMode || model.message == "" || len(fake.saves) != 0 {
			t.Fatalf("%s = %q: mode %d, message %q, saves %d", testCase.row, testCase.text, model.settings.mode, model.message, len(fake.saves))
		}
	}
}

func TestFailedSaveShowsErrorAndKeepsEditing(t *testing.T) {
	fake, actions := newFakeSettings()
	fake.failSave = true
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
	model = editRow(model, "Stop when deleting over", "3")
	if model.message != errSaveFailed.Error() || model.settings.mode != settingsEditMode || model.settings.saving {
		t.Fatalf("message %q, mode %d, saving %v", model.message, model.settings.mode, model.settings.saving)
	}
}

func TestTypedShortcutsDoNotActInsideAnInput(t *testing.T) {
	_, actions := newFakeSettings()
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos"), testDrive(t, "drive-2", "Docs")}, actions)
	model = selectRow(model, "Name")
	model, _ = enterOn(model)

	model, cmd := sendText(model, "q")
	if isQuit(cmd) {
		t.Fatal("q quit while editing")
	}
	model = sendRunes(model, "1[]3")
	if model.page != pageSettings || shownID(model) != "drive-1" {
		t.Fatalf("page %d, shown %q: a shortcut acted inside the input", model.page, shownID(model))
	}
	if model.settings.input.value != "Photosq1[]3" {
		t.Fatalf("input %q", model.settings.input.value)
	}
}

func TestCtrlCStillQuitsWhileEditing(t *testing.T) {
	_, actions := newFakeSettings()
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
	model = selectRow(model, "Name")
	model, _ = enterOn(model)
	_, cmd := sendKey(model, tea.KeyMsg{Type: tea.KeyCtrlC})
	if !isQuit(cmd) {
		t.Fatal("ctrl+c did not quit while editing")
	}
}

func TestIgnoreRemoveKeepsOtherPatternsInOrder(t *testing.T) {
	fake, actions := newFakeSettings()
	drive := testDrive(t, "drive-1", "Photos")
	drive.Ignore = []string{"p1", "p2", "p3"}
	model := newSettingsModel([]DashboardDrive{drive}, actions)
	model = selectRow(model, "Ignored files")
	model, _ = enterOn(model)
	model, _ = sendKey(model, tea.KeyMsg{Type: tea.KeyDown})
	model, _ = sendText(model, "x")
	model, cmd := sendText(model, "y")
	settleSettings(model, cmd)
	want := map[string]any{config.KeyIgnore: []string{"p1", "p3"}}
	if len(fake.saves) != 1 || !reflect.DeepEqual(fake.saves[0].changes, want) {
		t.Fatalf("saves %+v, want %+v", fake.saves, want)
	}
}

func TestIgnoreAddAppendsOnePattern(t *testing.T) {
	fake, actions := newFakeSettings()
	drive := testDrive(t, "drive-1", "Photos")
	drive.Ignore = []string{"p1", "p2"}
	model := newSettingsModel([]DashboardDrive{drive}, actions)
	model = selectRow(model, "Ignored files")
	model, _ = enterOn(model)
	for range 2 {
		model, _ = sendKey(model, tea.KeyMsg{Type: tea.KeyDown})
	}
	model, _ = enterOn(model)
	model = sendRunes(model, "*.tmp")
	model, cmd := enterOn(model)
	settleSettings(model, cmd)
	want := map[string]any{config.KeyIgnore: []string{"p1", "p2", config.IgnorePattern("*.tmp")}}
	if len(fake.saves) != 1 || !reflect.DeepEqual(fake.saves[0].changes, want) {
		t.Fatalf("saves %+v, want %+v", fake.saves, want)
	}
}

func TestRemoveDriveOnlyAfterY(t *testing.T) {
	fake, actions := newFakeSettings()
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
	model = selectRow(model, "Remove this drive")
	model, _ = enterOn(model)
	model, cmd := sendText(model, "n")
	settleSettings(model, cmd)
	if len(fake.removes) != 0 || model.settings.mode != settingsRowsMode {
		t.Fatalf("n removed %v or left mode %d", fake.removes, model.settings.mode)
	}
	model = selectRow(model, "Remove this drive")
	model, _ = enterOn(model)
	model, cmd = sendText(model, "y")
	settleSettings(model, cmd)
	if len(fake.removes) != 1 || fake.removes[0] != "drive-1" {
		t.Fatalf("removes %v, want [drive-1]", fake.removes)
	}
}

func TestPageRowsCloseWithTheirRequest(t *testing.T) {
	cases := []struct {
		row  string
		want DashboardRequest
	}{
		{"Folder on this PC", RequestChangeFolders},
		{"Folder on Google Drive", RequestChangeFolders},
		{"Google account", RequestReconnect},
		{"Add another drive", RequestAddDrive},
	}
	for _, testCase := range cases {
		_, actions := newFakeSettings()
		model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
		model = selectRow(model, testCase.row)
		model, cmd := enterOn(model)
		if model.request != testCase.want || !isQuit(cmd) {
			t.Fatalf("%s: request %d, quit %v, want request %d", testCase.row, model.request, isQuit(cmd), testCase.want)
		}
	}
}

func TestProblemHidesRowsThatNeedTheSettings(t *testing.T) {
	_, actions := newFakeSettings()
	drive := testDrive(t, "drive-1", "Photos")
	drive.Config = nil
	drive.Problem = "The settings file cannot be read."
	model := newSettingsModel([]DashboardDrive{drive}, actions)
	view := model.settingsView(100)
	if !strings.Contains(view, drive.Problem) || !strings.Contains(view, "Folder on this PC") {
		t.Fatalf("view does not show the problem and the folder row:\n%s", view)
	}
	if strings.Contains(view, "Check for changes every") || strings.Contains(view, "Notifications") {
		t.Fatalf("view shows rows that need the settings:\n%s", view)
	}
}

func TestStartWithWindowsNeedsAutostartSupport(t *testing.T) {
	_, actions := newFakeSettings()
	actions.CanAutostart = false
	model := newSettingsModel([]DashboardDrive{testDrive(t, "drive-1", "Photos")}, actions)
	for _, info := range model.visibleSettings() {
		if info.label == "Start with Windows" {
			t.Fatal("autostart row shown without autostart support")
		}
	}
}
