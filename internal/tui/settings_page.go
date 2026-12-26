package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/config"
)

// ============================
// Config
// ============================

const (
	msPerSecond          = 1000
	msPerMinute          = 60 * msPerSecond
	minIntervalMinutes   = 1
	maxIntervalMinutes   = 1440
	maxPercent           = 100
	rootFolderID         = "root"
	noLimitText          = "no limit"
	connectedText        = "Connected"
	removeNote           = "files stay on this PC and on Google Drive"
	settingsHeading      = "SETTINGS"
	settingsSavedText    = "Saved"
	settingsLabelWidth   = 26
	settingsPanelInset   = 8
	minInputWidth        = 4
	settingsChromeLines  = 10
	minSettingsRows      = 3
	ignoreHeading        = "IGNORED FILES"
	ignoreAddLabel       = "Add a name (for example *.tmp or node_modules)"
	removeFormat         = "Remove %s? Its files stay where they are. y remove · n keep"
	ignoreRemoveFormat   = "Remove %s from ignored files? y/n"
	minutesError         = "Type whole minutes from 1 to 1440."
	countError           = "Type a whole number, 0 or more."
	percentError         = "Type a number from 0 to 100."
	ignoreNameError      = "Type a name, for example *.tmp."
	settingsRowsFooter   = "up/down move · enter change · tab navigate · q quit"
	settingsEditFooter   = "enter save · esc cancel · ctrl+c quit"
	settingsRemoveFooter = "y remove · n keep · ctrl+c quit"
	ignoreListFooter     = "up/down move · enter add · x remove · esc close · ctrl+c quit"
	ignoreAddFooter      = "enter add · esc cancel · ctrl+c quit"
	ignoreRemoveFooter   = "y remove · n keep · ctrl+c quit"
)

// ============================
// Types
// ============================

type settingKind int

const (
	rowName settingKind = iota
	rowFolderOnPC
	rowFolderOnDrive
	rowAccount
	rowInterval
	rowDeletionCount
	rowDeletionPercent
	rowNotifications
	rowIgnored
	rowAutostart
	rowAddDrive
	rowRemoveDrive
)

type settingInfo struct {
	kind           settingKind
	label          string
	needsConfig    bool
	needsAutostart bool
}

// settingInfos lists the rows in the order they show. A row that needs the settings file is hidden when it cannot be read.
var settingInfos = []settingInfo{
	{kind: rowName, label: "Name"},
	{kind: rowFolderOnPC, label: "Folder on this PC"},
	{kind: rowFolderOnDrive, label: "Folder on Google Drive", needsConfig: true},
	{kind: rowAccount, label: "Google account"},
	{kind: rowInterval, label: "Check for changes every", needsConfig: true},
	{kind: rowDeletionCount, label: "Stop when deleting over", needsConfig: true},
	{kind: rowDeletionPercent, label: "or more than", needsConfig: true},
	{kind: rowNotifications, label: "Notifications", needsConfig: true},
	{kind: rowIgnored, label: "Ignored files"},
	{kind: rowAutostart, label: "Start with Windows", needsAutostart: true},
	{kind: rowAddDrive, label: "Add another drive"},
	{kind: rowRemoveDrive, label: "Remove this drive"},
}

type settingsMode int

const (
	settingsRowsMode settingsMode = iota
	settingsEditMode
	settingsRemoveMode
	settingsIgnoreMode
	settingsIgnoreAddMode
	settingsIgnoreRemoveMode
)

type settingsState struct {
	mode    settingsMode
	editing settingKind
	rows    choiceList
	ignore  choiceList
	input   inputLine
	saving  bool
}

func (state settingsState) inIgnoreList() bool {
	return state.mode == settingsIgnoreMode || state.mode == settingsIgnoreAddMode || state.mode == settingsIgnoreRemoveMode
}

// ============================
// Labels and values
// ============================

func (model Model) visibleSettings() []settingInfo {
	hasConfig := model.shownDrive().Config != nil
	visible := make([]settingInfo, 0, len(settingInfos))
	for _, info := range settingInfos {
		if (info.needsConfig && !hasConfig) || (info.needsAutostart && !model.actions.CanAutostart) {
			continue
		}
		visible = append(visible, info)
	}
	return visible
}

func (model Model) rowLabels(width int) []string {
	infos := model.visibleSettings()
	labels := make([]string, 0, len(infos))
	for _, info := range infos {
		value := model.settingValue(info.kind)
		if model.settings.mode == settingsEditMode && info.kind == model.settings.editing {
			value = model.settings.input.view(max(width-settingsLabelWidth, minInputWidth))
		}
		labels = append(labels, fmt.Sprintf("%-*s %s", settingsLabelWidth, info.label, value))
	}
	return labels
}

func (model Model) settingValue(kind settingKind) string {
	drive := model.shownDrive()
	switch kind {
	case rowName:
		return drive.Drive.Name
	case rowFolderOnPC:
		return drive.SyncRoot
	case rowFolderOnDrive:
		return driveFolderText(drive)
	case rowAccount:
		return fallback(drive.Email, connectedText)
	case rowInterval:
		return intervalText(drive.Config.PeriodicSyncIntervalMs)
	case rowDeletionCount:
		return countText(drive.Config.MaxDeletionsPerSync)
	case rowDeletionPercent:
		return percentText(drive.Config.MaxDeletionPercent)
	case rowNotifications:
		return onOff(drive.Config.DesktopNotifications)
	case rowIgnored:
		return strconv.Itoa(len(drive.Ignore))
	case rowAutostart:
		return onOff(model.actions.Autostart())
	case rowRemoveDrive:
		return removeNote
	}
	return ""
}

func driveFolderText(drive DashboardDrive) string {
	if drive.Drive.RemotePath != "" {
		return drive.Drive.RemotePath
	}
	if drive.Config.RemoteFolderID == rootFolderID {
		return everythingLabel
	}
	return drive.Config.RemoteFolderID
}

// intervalText shows seconds too, because the settings file allows less than a minute.
func intervalText(milliseconds int) string {
	switch {
	case milliseconds < msPerMinute:
		return fmt.Sprintf("%d seconds", milliseconds/msPerSecond)
	case milliseconds == msPerMinute:
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", milliseconds/msPerMinute)
}

func countText(count int) string {
	if count == 0 {
		return noLimitText
	}
	return fmt.Sprintf("%d files", count)
}

func percentText(percent float64) string {
	if percent == 0 {
		return noLimitText
	}
	return strconv.FormatFloat(percent, 'f', -1, 64) + "% of all files"
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (model Model) patternLabels() []string {
	patterns := model.shownDrive().Ignore
	labels := make([]string, 0, len(patterns)+1)
	for _, pattern := range patterns {
		labels = append(labels, config.IgnoreName(pattern))
	}
	return append(labels, ignoreAddLabel)
}

// ============================
// View
// ============================

func (model Model) settingsView(width int) string {
	inner := width - settingsPanelInset
	var lines []string
	if problem := model.shownDrive().Problem; problem != "" {
		lines = append(lines, wrapText(problem, inner))
	}
	if model.settings.inIgnoreList() {
		lines = append(lines, model.ignoreLines(inner)...)
	} else {
		lines = append(lines, model.rowLines(inner)...)
	}
	return panelStyle.Width(width - 4).Render(settingsHeading + "\n" + strings.Join(lines, "\n"))
}

func settingsListRows(height int) int {
	return max(minSettingsRows, height-settingsChromeLines)
}

func (model Model) rowLines(width int) []string {
	list := model.settings.rows
	list.labels = model.rowLabels(width)
	lines := []string{list.view(settingsListRows(model.height), width)}
	if model.settings.mode == settingsRemoveMode {
		lines = append(lines, "", errorStyle.Render(fmt.Sprintf(removeFormat, model.shownDrive().Drive.Name)))
	}
	return lines
}

func (model Model) ignoreLines(width int) []string {
	labels := model.patternLabels()
	if model.settings.mode == settingsIgnoreAddMode {
		labels[len(labels)-1] = model.settings.input.view(width)
	}
	list := model.settings.ignore
	list.labels = labels
	lines := []string{ignoreHeading, list.view(settingsListRows(model.height), width)}
	if model.settings.mode == settingsIgnoreRemoveMode {
		lines = append(lines, "", errorStyle.Render(model.ignoreRemovePrompt()))
	}
	return lines
}

func (model Model) ignoreRemovePrompt() string {
	patterns := model.shownDrive().Ignore
	index := model.settings.ignore.cursor
	if index >= len(patterns) {
		return ""
	}
	return fmt.Sprintf(ignoreRemoveFormat, config.IgnoreName(patterns[index]))
}

func (model Model) settingsFooter() string {
	switch model.settings.mode {
	case settingsEditMode:
		return settingsEditFooter
	case settingsRemoveMode:
		return settingsRemoveFooter
	case settingsIgnoreMode:
		return ignoreListFooter
	case settingsIgnoreAddMode:
		return ignoreAddFooter
	case settingsIgnoreRemoveMode:
		return ignoreRemoveFooter
	}
	return settingsRowsFooter
}

// ============================
// Keys
// ============================

// updateSettingsKey reports false for keys the page does not use, so the page shortcuts still work.
func (model Model) updateSettingsKey(message tea.KeyMsg) (Model, tea.Cmd, bool) {
	if model.settings.saving {
		return model, nil, true
	}
	switch model.settings.mode {
	case settingsEditMode:
		updated, cmd := model.editKey(message)
		return updated, cmd, true
	case settingsRemoveMode:
		updated, cmd := model.removeKey(message)
		return updated, cmd, true
	case settingsIgnoreMode:
		updated, cmd := model.ignoreListKey(message)
		return updated, cmd, true
	case settingsIgnoreAddMode:
		updated, cmd := model.ignoreAddKey(message)
		return updated, cmd, true
	case settingsIgnoreRemoveMode:
		updated, cmd := model.ignoreRemoveKey(message)
		return updated, cmd, true
	}
	return model.rowsKey(message)
}

func (model Model) rowsKey(message tea.KeyMsg) (Model, tea.Cmd, bool) {
	model.settings.rows.setLabels(model.rowLabels(model.width))
	if model.settings.rows.moveKey(message) {
		return model, nil, true
	}
	if message.Type != tea.KeyEnter {
		return model, nil, false
	}
	infos := model.visibleSettings()
	if cursor := model.settings.rows.cursor; cursor < len(infos) {
		updated, cmd := model.activateSetting(infos[cursor].kind)
		return updated, cmd, true
	}
	return model, nil, true
}

func (model Model) activateSetting(kind settingKind) (Model, tea.Cmd) {
	drive := model.shownDrive()
	switch kind {
	case rowName:
		return model.startEdit(kind, drive.Drive.Name)
	case rowFolderOnPC, rowFolderOnDrive:
		return model.closeWith(RequestChangeFolders)
	case rowAccount:
		return model.closeWith(RequestReconnect)
	case rowInterval:
		return model.startEdit(kind, strconv.Itoa(drive.Config.PeriodicSyncIntervalMs/msPerMinute))
	case rowDeletionCount:
		return model.startEdit(kind, strconv.Itoa(drive.Config.MaxDeletionsPerSync))
	case rowDeletionPercent:
		return model.startEdit(kind, strconv.FormatFloat(drive.Config.MaxDeletionPercent, 'f', -1, 64))
	case rowNotifications:
		return model.startSave(settingsRowsMode, map[string]any{config.KeyDesktopNotifications: !drive.Config.DesktopNotifications})
	case rowIgnored:
		return model.openIgnoreList(), nil
	case rowAutostart:
		enabled := !model.actions.Autostart()
		set := model.actions.SetAutostart
		return model.startAction(settingsRowsMode, func() error { return set(enabled) })
	case rowAddDrive:
		return model.closeWith(RequestAddDrive)
	case rowRemoveDrive:
		model.settings.mode = settingsRemoveMode
	}
	return model, nil
}

func (model Model) closeWith(request DashboardRequest) (Model, tea.Cmd) {
	model.request = request
	return model, tea.Quit
}

func (model Model) startEdit(kind settingKind, value string) (Model, tea.Cmd) {
	model.settings.mode = settingsEditMode
	model.settings.editing = kind
	model.settings.input.set(value)
	model.message = ""
	return model, nil
}

func (model Model) openIgnoreList() Model {
	model.settings.mode = settingsIgnoreMode
	model.settings.ignore.reset(model.patternLabels())
	return model
}

func (model Model) editKey(message tea.KeyMsg) (Model, tea.Cmd) {
	switch message.Type {
	case tea.KeyEsc:
		model.settings.mode = settingsRowsMode
		model.message = ""
		return model, nil
	case tea.KeyEnter:
		return model.commitEdit()
	}
	model.settings.input.typeKey(message)
	return model, nil
}

func (model Model) commitEdit() (Model, tea.Cmd) {
	text := strings.TrimSpace(model.settings.input.value)
	switch model.settings.editing {
	case rowName:
		return model.renameTo(text)
	case rowInterval:
		minutes, err := strconv.Atoi(text)
		if err != nil || minutes < minIntervalMinutes || minutes > maxIntervalMinutes {
			return model.refuse(minutesError)
		}
		return model.startSave(settingsRowsMode, map[string]any{config.KeyPeriodicSyncIntervalMs: minutes * msPerMinute})
	case rowDeletionCount:
		count, err := strconv.Atoi(text)
		if err != nil || count < 0 {
			return model.refuse(countError)
		}
		return model.startSave(settingsRowsMode, map[string]any{config.KeyMaxDeletionsPerSync: count})
	case rowDeletionPercent:
		percent, err := strconv.ParseFloat(text, 64)
		if err != nil || !(percent >= 0 && percent <= maxPercent) {
			return model.refuse(percentError)
		}
		return model.startSave(settingsRowsMode, map[string]any{config.KeyMaxDeletionPercent: percent})
	}
	return model, nil
}

func (model Model) renameTo(name string) (Model, tea.Cmd) {
	if name == "" {
		return model.refuse(emptyNameError)
	}
	rename, id := model.actions.Rename, model.shownDrive().Drive.ID
	return model.startAction(settingsRowsMode, func() error { return rename(id, name) })
}

func (model Model) refuse(text string) (Model, tea.Cmd) {
	model.message = text
	return model, nil
}

func (model Model) removeKey(message tea.KeyMsg) (Model, tea.Cmd) {
	switch message.String() {
	case "y":
		remove, id := model.actions.Remove, model.shownDrive().Drive.ID
		return model.startAction(settingsRowsMode, func() error { return remove(id) })
	case "n", "esc":
		model.settings.mode = settingsRowsMode
	}
	return model, nil
}

func (model Model) ignoreListKey(message tea.KeyMsg) (Model, tea.Cmd) {
	patterns := model.shownDrive().Ignore
	model.settings.ignore.setLabels(model.patternLabels())
	if model.settings.ignore.moveKey(message) {
		return model, nil
	}
	if message.Type == tea.KeyEsc {
		model.settings.mode = settingsRowsMode
		return model, nil
	}
	index := model.settings.ignore.cursor
	if index == len(patterns) && message.Type == tea.KeyEnter {
		model.settings.mode = settingsIgnoreAddMode
		model.settings.input.clear()
		return model, nil
	}
	if index < len(patterns) && (message.String() == "x" || message.Type == tea.KeyDelete) {
		model.settings.mode = settingsIgnoreRemoveMode
	}
	return model, nil
}

func (model Model) ignoreAddKey(message tea.KeyMsg) (Model, tea.Cmd) {
	switch message.Type {
	case tea.KeyEsc:
		model.settings.mode = settingsIgnoreMode
		return model, nil
	case tea.KeyEnter:
		return model.addIgnore()
	}
	model.settings.input.typeKey(message)
	return model, nil
}

func (model Model) addIgnore() (Model, tea.Cmd) {
	name := strings.TrimSpace(model.settings.input.value)
	if name == "" {
		return model.refuse(ignoreNameError)
	}
	patterns := append(slices.Clone(model.shownDrive().Ignore), config.IgnorePattern(name))
	return model.startSave(settingsIgnoreMode, map[string]any{config.KeyIgnore: patterns})
}

func (model Model) ignoreRemoveKey(message tea.KeyMsg) (Model, tea.Cmd) {
	switch message.String() {
	case "y":
		return model.dropPattern()
	case "n", "esc":
		model.settings.mode = settingsIgnoreMode
	}
	return model, nil
}

// dropPattern keeps every other pattern, in its order.
func (model Model) dropPattern() (Model, tea.Cmd) {
	patterns := model.shownDrive().Ignore
	index := model.settings.ignore.cursor
	if index >= len(patterns) {
		model.settings.mode = settingsIgnoreMode
		return model, nil
	}
	kept := slices.Delete(slices.Clone(patterns), index, index+1)
	return model.startSave(settingsIgnoreMode, map[string]any{config.KeyIgnore: kept})
}

// ============================
// Saving
// ============================

func (model Model) startSave(done settingsMode, changes map[string]any) (Model, tea.Cmd) {
	save, id := model.actions.Save, model.shownDrive().Drive.ID
	return model.startAction(done, func() error { return save(id, changes) })
}

// startAction runs one change in a tea.Cmd and ignores keys until it is done.
func (model Model) startAction(done settingsMode, action func() error) (Model, tea.Cmd) {
	model.settings.saving = true
	return model, func() tea.Msg { return settingsDoneMsg{done: done, err: action()} }
}

func (model Model) onSettingsDone(message settingsDoneMsg) Model {
	model.settings.saving = false
	if message.err != nil {
		model.message = message.err.Error()
		return model
	}
	model.settings.mode = message.done
	model.settings.input.clear()
	model.message = settingsSavedText
	return model
}
