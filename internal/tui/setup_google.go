package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/drives"
)

// ============================
// Config
// ============================

const (
	downloadPollInterval = 2 * time.Second
	checkMark            = "✓"
	nextPageMark         = ">"
	noPage               = -1
	clientIntro          = "Google Drive needs a free key file that belongs to you. You make it once, in about 5 minutes. Page 1 opens by itself."
	nextPageHint         = " Press enter for the next page."
	clientDropText       = "Then drop the downloaded file into this window. You can drop more than one."
	foundFormat          = "Press enter to use from Downloads: %s"
	pageLinkIndent       = "     "
	noClientFile         = "Drop the downloaded key file into this window first."
	clientFooter         = "1-5 open a page · enter continue · esc back · ctrl+c quit"
	nextPageFooter       = "enter next page · 1-5 open a page · esc back · ctrl+c quit"
	accountsHeading      = "Choose the Google account for this drive, or connect another one."
	connectAnother       = "Connect another Google account"
	accountsFooter       = "up/down move · enter choose · esc quit"
	signInIntro          = "Your browser opened. Choose the Google account and allow access."
	signInWarning        = "Google may show a warning, because the app is your own. Click Advanced, then the Go to link with the name you gave your app."
	signInLinkText       = "No browser? Press o to open it again, or open this link:"
	openAgainKey         = "o"
	unknownEmail         = "The account that is already connected"
	accountCountFormat   = "Account %d of %d"
	signInRunFooter      = "esc cancel · ctrl+c quit"
	signInRetryFooter    = "enter try again · esc back"
	connectedHeading     = "Connected:"
	connectedLineFormat  = "  %s"
	signedContinue       = "Continue"
	signedSameClient     = "Connect another account with the same client file"
	signedOtherClient    = "Use another client file"
	signedContinueRow    = 0
	signedSameClientRow  = 1
	signedFooter         = "up/down move · enter choose · esc back"
	accountChoiceHeading = "Which account is this drive for?"
	accountChoiceFooter  = "up/down move · enter choose · esc back"
	jsonSuffix           = ".json"
	jsonQuotedSuffix     = `.json"`
)

type clientPage struct {
	label string
	url   string
}

var clientPages = []clientPage{
	{"Create a project", "https://console.cloud.google.com/projectcreate"},
	{"Turn on the Google Drive API: click Enable", "https://console.cloud.google.com/flows/enableapi?apiid=drive.googleapis.com"},
	{"Name the app: Get started, choose External, then Create", "https://console.cloud.google.com/auth/branding"},
	{"Click Publish app, or Google signs you out every 7 days", "https://console.cloud.google.com/auth/audience"},
	{"Create client, type Desktop app, then Download JSON", "https://console.cloud.google.com/auth/clients"},
}

// ============================
// Types
// ============================

type foundMsg struct {
	run   int
	paths []string
}

type pollMsg struct {
	run int
}

type openedMsg struct {
	index int
	err   error
}

type clientsReadMsg struct {
	run      int
	clients  []api.ClientFile
	problems []string
}

type signInURLMsg struct {
	run int
	url string
}

type signInReopenedMsg struct {
	run int
	err error
}

type signInDoneMsg struct {
	run     int
	account drives.Account
	err     error
}

// ============================
// Accounts screen
// ============================

func (m *setupModel) enterAccounts() tea.Cmd {
	m.choices.reset(append(accountEmails(m.accounts), connectAnother))
	return nil
}

func (m *setupModel) accountsKey(key tea.KeyMsg) tea.Cmd {
	if m.choices.moveKey(key) || key.Type != tea.KeyEnter {
		return nil
	}
	index := m.choices.cursor
	if index < len(m.accounts) {
		m.account = m.accounts[index]
		return m.enter(screenLocalFolder)
	}
	return m.enter(screenClients)
}

func (m *setupModel) accountsView() (string, string) {
	body := wrapText(accountsHeading, m.contentWidth()) + "\n\n" + m.listView()
	return body, accountsFooter
}

// accountLabel covers an account from before the email address was saved.
func accountLabel(account drives.Account) string {
	return fallback(account.Email, unknownEmail)
}

func accountEmails(accounts []drives.Account) []string {
	emails := make([]string, 0, len(accounts))
	for _, account := range accounts {
		emails = append(emails, accountLabel(account))
	}
	return emails
}

// ============================
// Client files screen
// ============================

func (m *setupModel) enterClients() tea.Cmd {
	m.input.clear()
	return tea.Batch(m.findCmd(), m.openFirstPage())
}

func (m *setupModel) openFirstPage() tea.Cmd {
	if slices.Contains(m.opened, true) {
		return nil
	}
	return m.openPage(0)
}

func (m *setupModel) findCmd() tea.Cmd {
	run := m.run
	find := m.actions.FoundClients
	return func() tea.Msg {
		return foundMsg{run: run, paths: find()}
	}
}

func (m *setupModel) onFound(message foundMsg) tea.Cmd {
	if !m.isCurrent(message.run) || m.screen != screenClients {
		return nil
	}
	m.found = message.paths
	run := message.run
	return tea.Tick(downloadPollInterval, func(time.Time) tea.Msg { return pollMsg{run: run} })
}

func (m *setupModel) onPoll(message pollMsg) tea.Cmd {
	if !m.isCurrent(message.run) || m.screen != screenClients {
		return nil
	}
	return m.findCmd()
}

func (m *setupModel) onOpened(message openedMsg) tea.Cmd {
	if message.err == nil {
		return nil
	}
	m.opened[message.index] = false
	if m.screen == screenClients {
		m.err = message.err.Error()
	}
	return nil
}

func (m *setupModel) clientsKey(key tea.KeyMsg) tea.Cmd {
	if key.Paste {
		m.input.typeKey(key)
		return m.readInput()
	}
	if m.input.empty() && isPageKey(key) {
		return m.openPage(int(key.Runes[0] - '1'))
	}
	if key.Type == tea.KeyEnter {
		return m.readEntered()
	}
	if m.input.typeKey(key) && m.typedClientsReady() {
		return m.readInput()
	}
	return nil
}

func isPageKey(key tea.KeyMsg) bool {
	if key.Type != tea.KeyRunes || len(key.Runes) != 1 {
		return false
	}
	return key.Runes[0] >= '1' && key.Runes[0] < '1'+rune(len(clientPages))
}

func (m *setupModel) openPage(index int) tea.Cmd {
	m.opened[index] = true
	open := m.actions.OpenLink
	url := clientPages[index].url
	return func() tea.Msg {
		return openedMsg{index: index, err: open(url)}
	}
}

// nextPage is the page that enter opens, or noPage when enter does something else.
func (m *setupModel) nextPage() int {
	if !m.input.empty() || len(m.found) > 0 {
		return noPage
	}
	return slices.Index(m.opened, false)
}

func (m *setupModel) readEntered() tea.Cmd {
	if next := m.nextPage(); next != noPage {
		m.err = ""
		return m.openPage(next)
	}
	if m.input.empty() {
		return m.readPaths(m.found)
	}
	return m.readInput()
}

func (m *setupModel) readInput() tea.Cmd {
	return m.readPaths(DroppedPaths(m.input.value))
}

func (m *setupModel) readPaths(paths []string) tea.Cmd {
	if len(paths) == 0 {
		m.err = noClientFile
		return nil
	}
	m.input.clear()
	return readClientFilesCmd(m.newRun(), paths)
}

func (m *setupModel) typedClientsReady() bool {
	text := strings.TrimSpace(m.input.value)
	if !strings.HasSuffix(text, jsonSuffix) && !strings.HasSuffix(text, jsonQuotedSuffix) {
		return false
	}
	paths := DroppedPaths(text)
	if len(paths) == 0 {
		return false
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			return false
		}
	}
	return true
}

func readClientFilesCmd(run int, paths []string) tea.Cmd {
	return func() tea.Msg {
		var clients []api.ClientFile
		var problems []string
		seen := map[string]bool{}
		for _, path := range paths {
			client, err := api.ReadClientFile(path)
			if err != nil {
				problems = append(problems, filepath.Base(path)+": "+err.Error())
				continue
			}
			if !seen[client.ClientID] {
				seen[client.ClientID] = true
				clients = append(clients, client)
			}
		}
		return clientsReadMsg{run: run, clients: clients, problems: problems}
	}
}

func (m *setupModel) onClientsRead(message clientsReadMsg) tea.Cmd {
	if !m.isCurrent(message.run) {
		return nil
	}
	if len(message.clients) == 0 {
		m.err = strings.Join(message.problems, "\n")
		return m.findCmd()
	}
	m.queue = message.clients
	m.signInTotal = len(message.clients)
	m.lastClient = message.clients[len(message.clients)-1]
	m.signedNow = nil
	cmd := m.startSignIn()
	m.err = strings.Join(message.problems, "\n")
	return cmd
}

func (m *setupModel) clientsView() (string, string) {
	width := m.contentWidth()
	next := m.nextPage()
	intro, footer := clientIntro, clientFooter
	if next != noPage {
		intro += nextPageHint
		footer = nextPageFooter
	}
	lines := []string{wrapText(intro, width)}
	for index, page := range clientPages {
		lines = append(lines, pageRow(index, page, m.pageMark(index, next)), pageLinkIndent+dimStyle.Render(page.url))
	}
	lines = append(lines, "", wrapText(clientDropText, width), m.input.view(width))
	if len(m.found) > 0 {
		lines = append(lines, truncate(fmt.Sprintf(foundFormat, fileNames(m.found)), width))
	}
	return strings.Join(lines, "\n"), footer
}

func (m *setupModel) pageMark(index, next int) string {
	if m.opened[index] {
		return checkMark
	}
	if index == next {
		return nextPageMark
	}
	return " "
}

func pageRow(index int, page clientPage, mark string) string {
	return fmt.Sprintf("%s %d  %s", mark, index+1, page.label)
}

func fileNames(paths []string) string {
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		names = append(names, filepath.Base(path))
	}
	return strings.Join(names, ", ")
}

// ============================
// Sign-in screen
// ============================

func (m *setupModel) startReconnect() tea.Cmd {
	if len(m.actions.Client.Content) == 0 {
		return m.enter(screenClients)
	}
	m.queue = []api.ClientFile{m.actions.Client}
	m.signInTotal = 1
	return m.startSignIn()
}

func (m *setupModel) startSignIn() tea.Cmd {
	m.enter(screenSignIn)
	m.signInFailed = false
	m.signInURL = ""
	ctx, run := m.task()
	client := m.queue[0]
	sign := m.actions.SignIn
	urls := make(chan string, 1)
	showURL := func(url string) {
		select {
		case urls <- url:
		default:
		}
	}
	return tea.Batch(signInCmd(sign, ctx, run, client, showURL), waitForSignInURL(ctx, run, urls))
}

func signInCmd(sign func(context.Context, api.ClientFile, func(string)) (drives.Account, error), ctx context.Context, run int, client api.ClientFile, showURL func(string)) tea.Cmd {
	return func() tea.Msg {
		account, err := sign(ctx, client, showURL)
		return signInDoneMsg{run: run, account: account, err: err}
	}
}

func waitForSignInURL(ctx context.Context, run int, urls <-chan string) tea.Cmd {
	return func() tea.Msg {
		select {
		case url := <-urls:
			return signInURLMsg{run: run, url: url}
		case <-ctx.Done():
			return nil
		}
	}
}

func (m *setupModel) signInKey(key tea.KeyMsg) tea.Cmd {
	if key.Type == tea.KeyEnter && m.signInFailed {
		return m.startSignIn()
	}
	if key.String() == openAgainKey && m.signInURL != "" {
		return m.openSignInPage()
	}
	return nil
}

func (m *setupModel) openSignInPage() tea.Cmd {
	run, open, url := m.run, m.actions.OpenLink, m.signInURL
	return func() tea.Msg {
		return signInReopenedMsg{run: run, err: open(url)}
	}
}

func (m *setupModel) onSignInReopened(message signInReopenedMsg) tea.Cmd {
	if m.isCurrent(message.run) && message.err != nil {
		m.err = message.err.Error()
	}
	return nil
}

func (m *setupModel) onSignInURL(message signInURLMsg) tea.Cmd {
	if m.isCurrent(message.run) && m.screen == screenSignIn {
		m.signInURL = message.url
	}
	return nil
}

func (m *setupModel) onSignInDone(message signInDoneMsg) tea.Cmd {
	if !m.isCurrent(message.run) {
		return nil
	}
	if message.err != nil {
		m.err = message.err.Error()
		m.signInFailed = true
		m.signInURL = ""
		return nil
	}
	m.accounts = upsertAccount(m.accounts, message.account)
	if m.actions.Task == TaskReconnect {
		m.finished = true
		return m.quit()
	}
	m.signedNow = append(m.signedNow, message.account)
	m.queue = m.queue[1:]
	if len(m.queue) > 0 {
		return m.startSignIn()
	}
	return m.enter(screenSignedIn)
}

func (m *setupModel) signInView() (string, string) {
	width := m.contentWidth()
	var lines []string
	if m.signInTotal > 1 {
		lines = append(lines, fmt.Sprintf(accountCountFormat, m.signInTotal-len(m.queue)+1, m.signInTotal))
	}
	lines = append(lines, wrapText(signInIntro, width), wrapText(signInWarning, width))
	if m.signInURL != "" {
		lines = append(lines, "", signInLinkText, wrapText(m.signInURL, width))
	}
	footer := signInRunFooter
	if m.signInFailed {
		footer = signInRetryFooter
	}
	return strings.Join(lines, "\n"), footer
}

// ============================
// Signed-in screen
// ============================

func (m *setupModel) enterSignedIn() tea.Cmd {
	m.choices.reset([]string{signedContinue, signedSameClient, signedOtherClient})
	return nil
}

func (m *setupModel) signedInKey(key tea.KeyMsg) tea.Cmd {
	if m.choices.moveKey(key) || key.Type != tea.KeyEnter {
		return nil
	}
	switch m.choices.cursor {
	case signedContinueRow:
		return m.continueWithSignedIn()
	case signedSameClientRow:
		m.queue = []api.ClientFile{m.lastClient}
		m.signInTotal = 1
		return m.startSignIn()
	}
	return m.enter(screenClients)
}

func (m *setupModel) continueWithSignedIn() tea.Cmd {
	if len(m.accounts) > 1 {
		return m.enter(screenAccountChoice)
	}
	m.account = m.signedNow[len(m.signedNow)-1]
	return m.enter(screenLocalFolder)
}

func (m *setupModel) signedInView() (string, string) {
	width := m.contentWidth()
	lines := []string{connectedHeading}
	for _, account := range m.signedNow {
		lines = append(lines, truncate(fmt.Sprintf(connectedLineFormat, account.Email), width))
	}
	return strings.Join(lines, "\n") + "\n\n" + m.listView(), signedFooter
}

// ============================
// Account choice screen
// ============================

func (m *setupModel) enterAccountChoice() tea.Cmd {
	m.choices.reset(accountEmails(m.accounts))
	return nil
}

func (m *setupModel) accountChoiceKey(key tea.KeyMsg) tea.Cmd {
	if m.choices.moveKey(key) || key.Type != tea.KeyEnter {
		return nil
	}
	m.account = m.accounts[m.choices.cursor]
	return m.enter(screenLocalFolder)
}

func (m *setupModel) accountChoiceView() (string, string) {
	return wrapText(accountChoiceHeading, m.contentWidth()) + "\n\n" + m.listView(), accountChoiceFooter
}
