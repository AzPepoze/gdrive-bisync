package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/desktop"
)

// ============================
// Config
// ============================

const (
	localHeading      = "Press enter to choose a folder, or drop one here. Files in it will be synced both ways."
	relativePathError = `Type the whole path, for example C:\Users\you\Drive`
	localFooter       = "enter choose · esc back · ctrl+c quit"
	drivePathRoot     = "Google Drive"
	pathLineFormat    = "Path: %s"
	driveFolderFormat = "Drive folder: %s"
	everythingLabel   = "Everything in My Drive"
	sharedDriveFormat = "Shared drive: %s"
	thisFolderFormat  = "This folder: %s"
	loadingText       = "Loading…"
	driveFooter       = "up/down move · right or space open · left up · enter choose · esc back"
	driveRetryFooter  = "enter try again · esc back"
	nameHeading       = "Name for this drive"
	emptyNameError    = "Type a name for this drive."
	nameFooter        = "enter continue · esc back · ctrl+c quit"
	pathSeparator     = " / "
)

// ============================
// Types
// ============================

type levelLoadedMsg struct {
	run   int
	items []api.Folder
	err   error
}

type pickedMsg struct {
	run  int
	path string
	err  error
}

type localCheckedMsg struct {
	run  int
	path string
	err  error
}

// ============================
// Folder on this PC
// ============================

func (m *setupModel) enterLocal() tea.Cmd {
	m.input.set(m.actions.LocalPath)
	return nil
}

func (m *setupModel) startChangeFolders() tea.Cmd {
	m.name = m.actions.Drive.Name
	m.account = accountFor(m.accounts, m.actions.Drive.AccountID)
	return m.enter(screenLocalFolder)
}

func (m *setupModel) localKey(key tea.KeyMsg) tea.Cmd {
	if m.input.typeKey(key) || key.Type != tea.KeyEnter {
		return nil
	}
	return m.chooseLocal()
}

func (m *setupModel) chooseLocal() tea.Cmd {
	text := m.input.value
	if strings.TrimSpace(text) == "" {
		return m.pickFolder()
	}
	path := firstPath(text)
	if !filepath.IsAbs(path) {
		m.err = relativePathError
		return nil
	}
	return m.checkLocal(path)
}

func firstPath(text string) string {
	paths := DroppedPaths(text)
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func (m *setupModel) pickFolder() tea.Cmd {
	m.locked = true
	m.err = ""
	run := m.newRun()
	pick := m.actions.PickFolder
	return func() tea.Msg {
		path, err := pick()
		return pickedMsg{run: run, path: path, err: err}
	}
}

func (m *setupModel) checkLocal(path string) tea.Cmd {
	run := m.newRun()
	check := m.actions.CheckLocalPath
	return func() tea.Msg {
		return localCheckedMsg{run: run, path: path, err: check(path)}
	}
}

func (m *setupModel) onPicked(message pickedMsg) tea.Cmd {
	m.locked = false
	if !m.isCurrent(message.run) || errors.Is(message.err, desktop.ErrCancelled) {
		return nil
	}
	if message.err != nil {
		m.err = message.err.Error()
		return nil
	}
	return m.checkLocal(message.path)
}

func (m *setupModel) onLocalChecked(message localCheckedMsg) tea.Cmd {
	if !m.isCurrent(message.run) {
		return nil
	}
	if message.err != nil {
		m.err = message.err.Error()
		return nil
	}
	m.localPath = message.path
	m.stack = nil
	return m.enter(screenDriveFolder)
}

func (m *setupModel) localView() (string, string) {
	width := m.contentWidth()
	return wrapText(localHeading, width) + "\n\n" + m.input.view(width), localFooter
}

// ============================
// Folder on Google Drive
// ============================

func (m *setupModel) enterDriveFolder() tea.Cmd {
	return m.loadLevel()
}

func (m *setupModel) loadLevel() tea.Cmd {
	ctx, run := m.task()
	m.loading = true
	m.err = ""
	m.items = nil
	m.choices.reset(nil)
	account := m.account.ID
	if len(m.stack) == 0 {
		roots := m.actions.Roots
		return func() tea.Msg {
			folders, err := roots(ctx, account)
			return levelLoadedMsg{run: run, items: folders, err: err}
		}
	}
	top := m.stack[len(m.stack)-1]
	children := m.actions.Folders
	return func() tea.Msg {
		folders, err := children(ctx, account, top.ID)
		return levelLoadedMsg{run: run, items: append([]api.Folder{top}, folders...), err: err}
	}
}

func (m *setupModel) onLevelLoaded(message levelLoadedMsg) tea.Cmd {
	if !m.isCurrent(message.run) {
		return nil
	}
	m.loading = false
	if message.err != nil {
		m.err = message.err.Error()
		return nil
	}
	m.items = message.items
	m.choices.reset(m.folderLabels())
	return nil
}

func (m *setupModel) folderLabels() []string {
	labels := make([]string, 0, len(m.items))
	for index, folder := range m.items {
		labels = append(labels, m.rowLabel(index, folder))
	}
	return labels
}

func (m *setupModel) rowLabel(index int, folder api.Folder) string {
	if len(m.stack) == 0 {
		if index == 0 {
			return everythingLabel
		}
		return fmt.Sprintf(sharedDriveFormat, folder.Name)
	}
	if index == 0 {
		return fmt.Sprintf(thisFolderFormat, folder.Name)
	}
	return folder.Name
}

func (m *setupModel) driveFolderKey(key tea.KeyMsg) tea.Cmd {
	if m.choices.moveKey(key) {
		return nil
	}
	switch {
	case key.Type == tea.KeyLeft:
		return m.goUp()
	case key.Type == tea.KeyEnter:
		return m.enterRow()
	case key.Type == tea.KeyRight || isSpaceKey(key):
		return m.openRow()
	}
	return nil
}

func (m *setupModel) openRow() tea.Cmd {
	index := m.choices.cursor
	if index >= len(m.items) || (len(m.stack) > 0 && index == 0) {
		return nil
	}
	m.stack = append(m.stack, m.items[index])
	return m.loadLevel()
}

func (m *setupModel) goUp() tea.Cmd {
	if len(m.stack) == 0 {
		return nil
	}
	m.stack = m.stack[:len(m.stack)-1]
	return m.loadLevel()
}

func (m *setupModel) enterRow() tea.Cmd {
	if m.err != "" {
		return m.loadLevel()
	}
	index := m.choices.cursor
	if index >= len(m.items) {
		return nil
	}
	folder := m.items[index]
	m.chosen = folder
	m.chosenPath = m.pathFor(folder)
	return m.enter(m.taskPlan().afterFolder)
}

func (m *setupModel) pathFor(folder api.Folder) string {
	names := make([]string, 0, len(m.stack)+1)
	for _, item := range m.stack {
		names = append(names, item.Name)
	}
	if len(m.stack) == 0 || folder.ID != m.stack[len(m.stack)-1].ID {
		names = append(names, folder.Name)
	}
	return strings.Join(names, pathSeparator)
}

func (m *setupModel) pathText() string {
	if len(m.stack) == 0 {
		return drivePathRoot
	}
	names := make([]string, 0, len(m.stack))
	for _, item := range m.stack {
		names = append(names, item.Name)
	}
	return strings.Join(names, pathSeparator)
}

func (m *setupModel) driveFolderView() (string, string) {
	lines := []string{truncate(fmt.Sprintf(pathLineFormat, m.pathText()), m.contentWidth()), ""}
	if m.loading {
		lines = append(lines, loadingText)
	} else {
		lines = append(lines, m.listView())
	}
	footer := driveFooter
	if m.err != "" {
		footer = driveRetryFooter
	}
	return strings.Join(lines, "\n"), footer
}

// ============================
// Drive name
// ============================

func (m *setupModel) enterDriveName() tea.Cmd {
	m.input.set(m.actions.FreeName(m.chosen.Name))
	return nil
}

func (m *setupModel) driveNameKey(key tea.KeyMsg) tea.Cmd {
	if m.input.typeKey(key) || key.Type != tea.KeyEnter {
		return nil
	}
	name := strings.TrimSpace(m.input.value)
	if name == "" {
		m.err = emptyNameError
		return nil
	}
	m.name = name
	return m.enter(screenCheck)
}

func (m *setupModel) driveNameView() (string, string) {
	width := m.contentWidth()
	body := wrapText(nameHeading, width) + "\n" + m.input.view(width) + "\n\n" + truncate(fmt.Sprintf(driveFolderFormat, m.chosenPath), width)
	return body, nameFooter
}
