package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const trashMinRows = 5
const trashChromeRows = 9
const trashFooterHint = "↑/↓ move · space mark · a all · enter restore · / filter"

// ============================
// Types
// ============================

type trashRestoredMsg struct {
	results []utils.RestoreResult
}

// ============================
// Helpers
// ============================

func visibleTrash(entries []utils.TrashEntry, filter string) []utils.TrashEntry {
	needle := strings.ToLower(filter)
	shown := make([]utils.TrashEntry, 0, len(entries))
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.OriginalPath), needle) {
			shown = append(shown, entry)
		}
	}
	return shown
}

func toggleMark(marks map[string]bool, id string) {
	if marks[id] {
		delete(marks, id)
		return
	}
	marks[id] = true
}

func allMarked(marks map[string]bool, shown []utils.TrashEntry) bool {
	if len(shown) == 0 {
		return false
	}
	for _, entry := range shown {
		if !marks[entry.ID] {
			return false
		}
	}
	return true
}

func markAll(marks map[string]bool, shown []utils.TrashEntry) {
	unmark := allMarked(marks, shown)
	for _, entry := range shown {
		if unmark {
			delete(marks, entry.ID)
		} else {
			marks[entry.ID] = true
		}
	}
}

func selectedEntries(shown []utils.TrashEntry, marks map[string]bool, cursor int) []utils.TrashEntry {
	marked := make([]utils.TrashEntry, 0, len(shown))
	for _, entry := range shown {
		if marks[entry.ID] {
			marked = append(marked, entry)
		}
	}
	if len(marked) > 0 {
		return marked
	}
	if cursor < 0 || cursor >= len(shown) {
		return nil
	}
	return []utils.TrashEntry{shown[cursor]}
}

func countDrive(entries []utils.TrashEntry) int {
	count := 0
	for _, entry := range entries {
		if entry.Location == utils.TrashLocationDrive {
			count++
		}
	}
	return count
}

func countSucceeded(results []utils.RestoreResult) int {
	count := 0
	for _, result := range results {
		if result.Err == nil {
			count++
		}
	}
	return count
}

func countSucceededDrive(results []utils.RestoreResult) int {
	count := 0
	for _, result := range results {
		if result.Err == nil && result.Entry.Location == utils.TrashLocationDrive {
			count++
		}
	}
	return count
}

func firstRestoreError(results []utils.RestoreResult) error {
	for _, result := range results {
		if result.Err != nil {
			return result.Err
		}
	}
	return nil
}

func restoreSummary(results []utils.RestoreResult) string {
	summary := fmt.Sprintf("Restored %d of %d", countSucceeded(results), len(results))
	if err := firstRestoreError(results); err != nil {
		summary += ": " + err.Error()
	}
	return summary
}

func clampCursor(cursor, count int) int {
	if cursor >= count {
		cursor = count - 1
	}
	if cursor < 0 {
		return 0
	}
	return cursor
}

func trashWindow(cursor, count, limit int) (int, int) {
	start := 0
	if cursor >= limit {
		start = cursor - limit + 1
	}
	end := min(start+limit, count)
	return start, end
}

func trashLocationLabel(location string) string {
	if location == utils.TrashLocationDrive {
		return "Drive"
	}
	return "Local"
}

func markLabel(marked bool) string {
	if marked {
		return "[x]"
	}
	return "[ ]"
}

func driveUntrasher(entries []utils.TrashEntry) utils.DriveUntrasher {
	if countDrive(entries) == 0 {
		return nil
	}
	httpClient, err := api.Authorize(context.Background())
	if err != nil {
		return nil
	}
	service, err := api.NewDriveService(httpClient)
	if err != nil {
		return nil
	}
	return service
}

func restoreCmd(syncRoot string, entries []utils.TrashEntry) tea.Cmd {
	return func() tea.Msg {
		drive := driveUntrasher(entries)
		results := utils.RestoreEntries(context.Background(), syncRoot, entries, drive)
		return trashRestoredMsg{results: results}
	}
}

// ============================
// Main logic
// ============================

func (model Model) shownTrash() []utils.TrashEntry {
	return visibleTrash(model.trash, model.filter)
}

func (model Model) selectedTrash() []utils.TrashEntry {
	return selectedEntries(model.shownTrash(), model.marks, model.cursor)
}

func (model Model) restorePrompt() string {
	selected := model.selectedTrash()
	return fmt.Sprintf("Restore %d items (%d from Google Drive)? y/n", len(selected), countDrive(selected))
}

func (model Model) updateTrashKey(key string) (Model, tea.Cmd, bool) {
	shown := model.shownTrash()
	switch key {
	case "up", "k":
		model.cursor = clampCursor(model.cursor-1, len(shown))
	case "down", "j":
		model.cursor = clampCursor(model.cursor+1, len(shown))
	case " ":
		if model.cursor < len(shown) {
			toggleMark(model.marks, shown[model.cursor].ID)
		}
	case "a":
		markAll(model.marks, shown)
	case "enter":
		if !model.restoring && len(model.selectedTrash()) > 0 {
			model.confirmRestore = true
		}
	default:
		return model, nil, false
	}
	return model, nil, true
}

func (model Model) updateRestoreConfirm(key string) (Model, tea.Cmd) {
	switch key {
	case "y", "enter":
		model.confirmRestore = false
		return model.startRestore()
	case "n", "esc":
		model.confirmRestore = false
	}
	return model, nil
}

func (model Model) startRestore() (Model, tea.Cmd) {
	selected := model.selectedTrash()
	if len(selected) == 0 {
		return model, nil
	}
	model.restoring = true
	model.message = fmt.Sprintf("Restoring %d…", len(selected))
	return model, restoreCmd(model.syncRoot, selected)
}

func (model Model) finishRestore(results []utils.RestoreResult) Model {
	model.restoring = false
	model.message = restoreSummary(results)
	if countSucceededDrive(results) > 0 {
		model.message += " · " + requestMessage(model.paths.SyncNowFile, "Sync requested")
	}
	model.marks = map[string]bool{}
	model.refresh()
	return model
}

func (model Model) trashView(width int) string {
	header := fmt.Sprintf("RECOVERABLE TRASH  %d entries", len(model.trash))
	return panelStyle.Width(width - 4).Render(header + "\n" + model.trashRows(model.shownTrash()))
}

func (model Model) trashRows(shown []utils.TrashEntry) string {
	if len(shown) == 0 {
		return dimStyle.Render("Nothing in trash")
	}
	limit := max(trashMinRows, model.height-trashChromeRows)
	start, end := trashWindow(model.cursor, len(shown), limit)
	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		lines = append(lines, model.trashRow(shown[i], i == model.cursor))
	}
	return strings.Join(lines, "\n")
}

func (model Model) trashRow(entry utils.TrashEntry, highlighted bool) string {
	line := fmt.Sprintf("%s  %-5s  %s  %s", markLabel(model.marks[entry.ID]), trashLocationLabel(entry.Location), displayTime(entry.DeletedAt), model.displayPath(entry.OriginalPath))
	if highlighted {
		return lipgloss.NewStyle().Reverse(true).Render(line)
	}
	return line
}
