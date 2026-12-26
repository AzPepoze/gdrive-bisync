package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ============================
// Config
// ============================

const (
	inputPrompt  = "> "
	inputCursor  = "█"
	listCursor   = "> "
	listNoCursor = "  "
	ellipsis     = "…"
)

// ============================
// Types
// ============================

type choiceList struct {
	labels []string
	cursor int
	top    int
}

type inputLine struct {
	value string
}

// ============================
// Main logic
// ============================

func (m *setupModel) View() string {
	body, keys := m.screenView()
	width := m.contentWidth()
	return strings.Join([]string{
		titleStyle.Render(m.taskPlan().title(m.actions.Drive.Name)),
		dimStyle.Render(m.stepLine()),
		"",
		body,
		"",
		errorStyle.Render(wrapText(m.err, width)),
		"",
		dimStyle.Render(wrapText(keys, width)),
	}, "\n")
}

func (m *setupModel) screenView() (string, string) {
	switch m.screen {
	case screenAccounts:
		return m.accountsView()
	case screenClients:
		return m.clientsView()
	case screenSignIn:
		return m.signInView()
	case screenSignedIn:
		return m.signedInView()
	case screenAccountChoice:
		return m.accountChoiceView()
	case screenLocalFolder:
		return m.localView()
	case screenDriveFolder:
		return m.driveFolderView()
	case screenDriveName:
		return m.driveNameView()
	case screenCheck:
		return m.checkView()
	case screenDone:
		return m.doneView()
	}
	return "", ""
}

func (m *setupModel) stepLine() string {
	plan := m.taskPlan()
	step := plan.steps[m.screen]
	return fmt.Sprintf(setupStepFormat, step, len(plan.names), plan.names[step-1])
}

func (m *setupModel) contentWidth() int {
	if m.width < 20 {
		return 20
	}
	return m.width
}

func (m *setupModel) listRows() int {
	return max(setupMinListRows, m.height-setupChromeLines)
}

func (m *setupModel) listView() string {
	return m.choices.view(m.listRows(), m.contentWidth())
}

func wrapText(text string, width int) string {
	return lipgloss.NewStyle().Width(width).Render(text)
}

// ============================
// Choice list
// ============================

func (list *choiceList) reset(labels []string) {
	list.labels = labels
	list.cursor = 0
	list.top = 0
}

func (list *choiceList) setLabels(labels []string) {
	list.labels = labels
	list.cursor = keepInRange(list.cursor, len(labels))
}

func (list *choiceList) moveKey(key tea.KeyMsg) bool {
	switch key.Type {
	case tea.KeyUp:
		list.cursor = keepInRange(list.cursor-1, len(list.labels))
	case tea.KeyDown:
		list.cursor = keepInRange(list.cursor+1, len(list.labels))
	default:
		return false
	}
	return true
}

func (list *choiceList) view(rows, width int) string {
	list.top = keepInView(list.top, list.cursor, rows)
	end := min(list.top+rows, len(list.labels))
	var lines []string
	for index := list.top; index < end; index++ {
		marker := listNoCursor
		if index == list.cursor {
			marker = listCursor
		}
		lines = append(lines, truncate(marker+list.labels[index], width))
	}
	return strings.Join(lines, "\n")
}

func keepInRange(value, count int) int {
	if count == 0 {
		return 0
	}
	return max(0, min(value, count-1))
}

func keepInView(top, cursor, rows int) int {
	if cursor < top {
		return cursor
	}
	if cursor >= top+rows {
		return cursor - rows + 1
	}
	return top
}

// ============================
// Input line
// ============================

func (line *inputLine) set(value string) {
	line.value = value
}

func (line *inputLine) clear() {
	line.value = ""
}

func (line *inputLine) empty() bool {
	return line.value == ""
}

func isSpaceKey(key tea.KeyMsg) bool {
	return key.Type == tea.KeySpace || (key.Type == tea.KeyRunes && string(key.Runes) == " ")
}

func (line *inputLine) typeKey(key tea.KeyMsg) bool {
	switch key.Type {
	case tea.KeyBackspace:
		line.deleteLast()
	case tea.KeySpace:
		line.value += " "
	case tea.KeyRunes:
		line.value += string(key.Runes)
	default:
		return false
	}
	return true
}

func (line *inputLine) deleteLast() {
	runes := []rune(line.value)
	if len(runes) > 0 {
		line.value = string(runes[:len(runes)-1])
	}
}

func (line *inputLine) view(width int) string {
	return keepTail(inputPrompt+line.value+inputCursor, width)
}

func keepTail(value string, width int) string {
	runes := []rune(value)
	if len(runes) <= width {
		return value
	}
	return ellipsis + string(runes[len(runes)-width+1:])
}
