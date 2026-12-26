package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/daemon"
	"gdrive-bisync/internal/drives"
)

// ============================
// Config
// ============================

const (
	comparingText       = "Comparing both folders. Nothing is changed yet."
	elapsedFormat       = "Elapsed %d s"
	addingText          = "Adding this drive…"
	matchText           = "Both sides already match."
	changingText        = "Saving these folders…"
	changeCheckFooter   = "enter save these folders · esc back · ctrl+c quit"
	checkFooter         = "enter add this drive · esc back · ctrl+c quit"
	checkRunFooter      = "esc cancel · ctrl+c quit"
	checkRetryFooter    = "enter try again · esc back"
	quitFooter          = "ctrl+c quit"
	summaryLineFormat   = "%-22s %s"
	summaryAccountLabel = "Google account"
	summaryLocalLabel   = "Folder on this PC"
	summaryDriveLabel   = "Folder on Google Drive"
	summaryNameLabel    = "Name"
	uploadFormat        = "Upload %d"
	downloadFormat      = "Download %d"
	newFoldersFormat    = "New folders %d"
	moveFormat          = "Move %d"
	deleteFormat        = "Delete %d"
	readyFormat         = "%s is ready."
	startLabel          = "Start syncing"
	addAnotherLabel     = "Add another drive"
	autostartOnLabel    = "[x] Start with Windows"
	autostartOffLabel   = "[ ] Start with Windows"
	doneFooter          = "up/down move · enter choose · space toggle · esc quit"
	doneStartRow        = 0
	doneAddRow          = 1
	doneAutostartRow    = 2
)

// ============================
// Types
// ============================

type previewMsg struct {
	run  int
	plan daemon.Plan
	err  error
}

type elapsedMsg struct {
	run int
}

type savedMsg struct {
	run   int
	drive drives.Drive
	err   error
}

// ============================
// Check and start: preview
// ============================

func (m *setupModel) enterCheck() tea.Cmd {
	return m.startPreview()
}

func (m *setupModel) startPreview() tea.Cmd {
	ctx, run := m.task()
	m.checking = true
	m.previewFailed = false
	m.elapsed = 0
	return tea.Batch(previewCmd(m.actions.Preview, ctx, run, m.newDrive()), tickSecond(run))
}

func previewCmd(preview func(context.Context, drives.NewDrive) (daemon.Plan, error), ctx context.Context, run int, request drives.NewDrive) tea.Cmd {
	return func() tea.Msg {
		plan, err := preview(ctx, request)
		return previewMsg{run: run, plan: plan, err: err}
	}
}

func tickSecond(run int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return elapsedMsg{run: run} })
}

func (m *setupModel) newDrive() drives.NewDrive {
	return drives.NewDrive{
		Name:           m.name,
		AccountID:      m.account.ID,
		RemoteFolderID: m.chosen.ID,
		RemotePath:     m.chosenPath,
		LocalPath:      m.localPath,
	}
}

func (m *setupModel) onPreview(message previewMsg) tea.Cmd {
	if !m.isCurrent(message.run) {
		return nil
	}
	m.checking = false
	if message.err != nil {
		m.err = message.err.Error()
		m.previewFailed = true
		return nil
	}
	m.plan = message.plan
	return nil
}

func (m *setupModel) onElapsed(message elapsedMsg) tea.Cmd {
	if !m.isCurrent(message.run) || !m.checking {
		return nil
	}
	m.elapsed++
	return tickSecond(message.run)
}

func (m *setupModel) checkKey(key tea.KeyMsg) tea.Cmd {
	if key.Type != tea.KeyEnter || m.checking {
		return nil
	}
	if m.previewFailed {
		return m.enter(screenCheck)
	}
	return m.startAdd()
}

func (m *setupModel) startAdd() tea.Cmd {
	m.locked = true
	m.err = ""
	run := m.newRun()
	return saveCmd(m.saveFunc(), run, m.newDrive())
}

func (m *setupModel) saveFunc() func(drives.NewDrive) (drives.Drive, error) {
	if m.actions.Task == TaskChangeFolders {
		change, drive := m.actions.ChangeFolders, m.actions.Drive
		return func(request drives.NewDrive) (drives.Drive, error) {
			return drive, change(request)
		}
	}
	return m.actions.AddDrive
}

func saveCmd(save func(drives.NewDrive) (drives.Drive, error), run int, request drives.NewDrive) tea.Cmd {
	return func() tea.Msg {
		drive, err := save(request)
		return savedMsg{run: run, drive: drive, err: err}
	}
}

func (m *setupModel) onSaved(message savedMsg) tea.Cmd {
	m.locked = false
	if !m.isCurrent(message.run) {
		return nil
	}
	if message.err != nil {
		m.err = message.err.Error()
		return nil
	}
	if m.actions.Task != TaskAddDrive {
		m.finished = true
		return m.quit()
	}
	m.added = append(m.added, message.drive)
	return m.enter(screenDone)
}

func (m *setupModel) checkView() (string, string) {
	if m.locked {
		return m.taskPlan().busy, quitFooter
	}
	if m.checking {
		return comparingText + "\n" + fmt.Sprintf(elapsedFormat, m.elapsed), checkRunFooter
	}
	if m.previewFailed {
		return "", checkRetryFooter
	}
	return m.summaryText(), m.taskPlan().confirm
}

func (m *setupModel) summaryText() string {
	width := m.contentWidth()
	lines := []string{
		summaryLine(summaryAccountLabel, accountLabel(m.account), width),
		summaryLine(summaryLocalLabel, m.localPath, width),
		summaryLine(summaryDriveLabel, m.chosenPath, width),
		summaryLine(summaryNameLabel, m.name, width),
		"",
	}
	lines = append(lines, m.countLines()...)
	if m.plan == (daemon.Plan{}) {
		lines = append(lines, "", matchText)
	}
	return strings.Join(lines, "\n")
}

func summaryLine(label, value string, width int) string {
	return truncate(fmt.Sprintf(summaryLineFormat, label, value), width)
}

func (m *setupModel) countLines() []string {
	counts := []struct {
		format string
		count  int
		warn   bool
	}{
		{uploadFormat, m.plan.Uploads, false},
		{downloadFormat, m.plan.Downloads, false},
		{newFoldersFormat, m.plan.Folders, false},
		{moveFormat, m.plan.Moves, false},
		{deleteFormat, m.plan.Deletions, true},
	}
	lines := make([]string, 0, len(counts))
	for _, count := range counts {
		line := fmt.Sprintf(count.format, count.count)
		if count.warn && count.count > 0 {
			line = errorStyle.Render(line)
		}
		lines = append(lines, line)
	}
	return lines
}

// ============================
// Done screen
// ============================

func (m *setupModel) enterDone() tea.Cmd {
	m.choices.reset(m.doneLabels())
	return nil
}

func (m *setupModel) doneLabels() []string {
	labels := []string{startLabel, addAnotherLabel}
	if m.actions.CanAutostart {
		labels = append(labels, autostartLabel(m.autostart))
	}
	return labels
}

func autostartLabel(on bool) string {
	if on {
		return autostartOnLabel
	}
	return autostartOffLabel
}

func (m *setupModel) doneKey(key tea.KeyMsg) tea.Cmd {
	if m.choices.moveKey(key) {
		return nil
	}
	if isSpaceKey(key) {
		return m.toggleAutostart()
	}
	if key.Type == tea.KeyEnter {
		return m.chooseDoneRow()
	}
	return nil
}

func (m *setupModel) toggleAutostart() tea.Cmd {
	if m.choices.cursor != doneAutostartRow {
		return nil
	}
	m.autostart = !m.autostart
	m.choices.setLabels(m.doneLabels())
	return nil
}

func (m *setupModel) chooseDoneRow() tea.Cmd {
	switch m.choices.cursor {
	case doneStartRow:
		m.finished = true
		return m.quit()
	case doneAddRow:
		return m.addAnother()
	case doneAutostartRow:
		return m.toggleAutostart()
	}
	return nil
}

func (m *setupModel) addAnother() tea.Cmd {
	if len(m.accounts) > 1 {
		return m.enter(screenAccounts)
	}
	return m.enter(screenLocalFolder)
}

func (m *setupModel) doneView() (string, string) {
	name := m.added[len(m.added)-1].Name
	return fmt.Sprintf(readyFormat, name) + "\n\n" + m.listView(), doneFooter
}
