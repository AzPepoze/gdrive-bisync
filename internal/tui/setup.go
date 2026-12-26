package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/daemon"
	"gdrive-bisync/internal/drives"
)

// ============================
// Config
// ============================

const (
	setupStepCount     = 5
	setupDefaultWidth  = 80
	setupDefaultHeight = 24
	setupMinListRows   = 3
	setupChromeLines   = 9
	setupTitle         = "gdrive-bisync setup"
	setupStepFormat    = "Step %d of %d  %s"
)

var setupStepNames = []string{"Google client", "Sign in", "Folder on this PC", "Folder on Google Drive", "Check and start"}

var screenSteps = map[setupScreen]int{
	screenAccounts:      1,
	screenClients:       1,
	screenSignIn:        2,
	screenSignedIn:      2,
	screenAccountChoice: 2,
	screenLocalFolder:   3,
	screenDriveFolder:   4,
	screenDriveName:     4,
	screenCheck:         5,
	screenDone:          5,
}

var setupBack = map[setupScreen]setupScreen{
	screenClients:       screenAccounts,
	screenSignIn:        screenClients,
	screenSignedIn:      screenClients,
	screenAccountChoice: screenSignedIn,
	screenLocalFolder:   screenAccounts,
	screenDriveFolder:   screenLocalFolder,
	screenDriveName:     screenDriveFolder,
	screenCheck:         screenLocalFolder,
}

// ============================
// Types
// ============================

type SetupActions struct {
	Accounts       []drives.Account
	FoundClients   func() []string
	SignIn         func(ctx context.Context, client api.ClientFile, showURL func(string)) (drives.Account, error)
	OpenLink       func(url string) error
	PickFolder     func() (string, error)
	CheckLocalPath func(path string) error
	Roots          func(ctx context.Context, accountID string) ([]api.Folder, error)
	Folders        func(ctx context.Context, accountID, parentID string) ([]api.Folder, error)
	Preview        func(ctx context.Context, request drives.NewDrive) (daemon.Plan, error)
	FreeName       func(wanted string) string
	AddDrive       func(request drives.NewDrive) (drives.Drive, error)
	CanAutostart   bool
	Autostart      bool // the state of the check box at the start
}

type SetupResult struct {
	Added     []drives.Drive
	Autostart bool
	Finished  bool
}

type setupScreen int

const (
	screenAccounts setupScreen = iota
	screenClients
	screenSignIn
	screenSignedIn
	screenAccountChoice
	screenLocalFolder
	screenDriveFolder
	screenDriveName
	screenCheck
	screenDone
)

type setupModel struct {
	ctx           context.Context
	actions       SetupActions
	width, height int
	screen        setupScreen
	err           string
	run           int
	cancel        context.CancelFunc
	start         tea.Cmd
	choices       choiceList
	input         inputLine
	locked        bool

	opened        []bool
	found         []string
	accounts      []drives.Account
	account       drives.Account
	queue         []api.ClientFile
	signInTotal   int
	lastClient    api.ClientFile
	signedNow     []drives.Account
	signInURL     string
	signInFailed  bool
	localPath     string
	items         []api.Folder
	stack         []api.Folder
	loading       bool
	chosen        api.Folder
	chosenPath    string
	name          string
	checking      bool
	previewFailed bool
	elapsed       int
	plan          daemon.Plan
	added         []drives.Drive
	autostart     bool
	finished      bool
}

func (m *setupModel) Init() tea.Cmd {
	return m.start
}

func (m *setupModel) result() SetupResult {
	return SetupResult{Added: m.added, Autostart: m.autostart, Finished: m.finished}
}

// ============================
// Update
// ============================

func (m *setupModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := message.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		return m, nil
	}
	if key, ok := message.(tea.KeyMsg); ok {
		return m, m.updateKey(key)
	}
	return m, m.handle(message)
}

func (m *setupModel) updateKey(key tea.KeyMsg) tea.Cmd {
	if key.Type == tea.KeyCtrlC {
		return m.quit()
	}
	if m.locked {
		return nil
	}
	if key.Type == tea.KeyEsc {
		return m.back()
	}
	return m.screenKey(key)
}

func (m *setupModel) handle(message tea.Msg) tea.Cmd {
	switch message := message.(type) {
	case foundMsg:
		return m.onFound(message)
	case pollMsg:
		return m.onPoll(message)
	case openedMsg:
		return m.onOpened(message)
	case clientsReadMsg:
		return m.onClientsRead(message)
	case signInURLMsg:
		return m.onSignInURL(message)
	case signInReopenedMsg:
		return m.onSignInReopened(message)
	case signInDoneMsg:
		return m.onSignInDone(message)
	case levelLoadedMsg:
		return m.onLevelLoaded(message)
	case pickedMsg:
		return m.onPicked(message)
	case localCheckedMsg:
		return m.onLocalChecked(message)
	case previewMsg:
		return m.onPreview(message)
	case elapsedMsg:
		return m.onElapsed(message)
	case addedMsg:
		return m.onAdded(message)
	}
	return nil
}

func (m *setupModel) screenKey(key tea.KeyMsg) tea.Cmd {
	switch m.screen {
	case screenAccounts:
		return m.accountsKey(key)
	case screenClients:
		return m.clientsKey(key)
	case screenSignIn:
		return m.signInKey(key)
	case screenSignedIn:
		return m.signedInKey(key)
	case screenAccountChoice:
		return m.accountChoiceKey(key)
	case screenLocalFolder:
		return m.localKey(key)
	case screenDriveFolder:
		return m.driveFolderKey(key)
	case screenDriveName:
		return m.driveNameKey(key)
	case screenCheck:
		return m.checkKey(key)
	case screenDone:
		return m.doneKey(key)
	}
	return nil
}

// ============================
// Navigation
// ============================

func (m *setupModel) first() tea.Cmd {
	if len(m.accounts) > 0 {
		return m.enter(screenAccounts)
	}
	return m.enter(screenClients)
}

func (m *setupModel) enter(screen setupScreen) tea.Cmd {
	m.stopTask()
	m.screen = screen
	m.err = ""
	return m.onEnter()
}

func (m *setupModel) onEnter() tea.Cmd {
	switch m.screen {
	case screenAccounts:
		return m.enterAccounts()
	case screenClients:
		return m.enterClients()
	case screenSignedIn:
		return m.enterSignedIn()
	case screenAccountChoice:
		return m.enterAccountChoice()
	case screenLocalFolder:
		return m.enterLocal()
	case screenDriveFolder:
		return m.enterDriveFolder()
	case screenDriveName:
		return m.enterDriveName()
	case screenCheck:
		return m.enterCheck()
	case screenDone:
		return m.enterDone()
	}
	return nil
}

func (m *setupModel) back() tea.Cmd {
	previous, ok := setupBack[m.screen]
	if !ok || (m.screen == screenClients && len(m.accounts) == 0) {
		return m.quit()
	}
	return m.enter(previous)
}

func (m *setupModel) quit() tea.Cmd {
	m.stopTask()
	return tea.Quit
}

func (m *setupModel) task() (context.Context, int) {
	m.stopTask()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	return ctx, m.run
}

func (m *setupModel) newRun() int {
	m.stopTask()
	return m.run
}

func (m *setupModel) stopTask() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.run++
}

func (m *setupModel) isCurrent(run int) bool {
	return run == m.run
}

// ============================
// Helpers
// ============================

func upsertAccount(accounts []drives.Account, account drives.Account) []drives.Account {
	for index := range accounts {
		if accounts[index].ID == account.ID {
			accounts[index] = account
			return accounts
		}
	}
	return append(accounts, account)
}

// ============================
// Entry point
// ============================

func RunSetup(ctx context.Context, actions SetupActions) (SetupResult, error) {
	model := newSetupModel(ctx, actions)
	_, err := tea.NewProgram(model, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	return model.result(), err
}

func newSetupModel(ctx context.Context, actions SetupActions) *setupModel {
	model := &setupModel{
		ctx:       ctx,
		actions:   actions,
		width:     setupDefaultWidth,
		height:    setupDefaultHeight,
		opened:    make([]bool, len(clientPages)),
		accounts:  append([]drives.Account(nil), actions.Accounts...),
		autostart: actions.Autostart,
	}
	model.start = model.first()
	return model
}
