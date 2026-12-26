package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/daemon"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
)

// ============================
// Config
// ============================

const (
	testAccountID   = "acc-1"
	testAccountMail = "me@example.com"
	testRootID      = "root-id"
	testRootName    = "My Drive"
)

// ============================
// Fakes
// ============================

type fakeSetup struct {
	accountFor      map[string]drives.Account
	found           []string
	opened          []string
	added           []drives.NewDrive
	changed         []drives.NewDrive
	previews        int
	previewFailures int
	overlap         bool
	blockSignIn     bool
	signInCanceled  bool
	signInClientIDs []string
}

func newFakeSetup() (*fakeSetup, SetupActions) {
	fake := &fakeSetup{accountFor: map[string]drives.Account{}}
	actions := SetupActions{
		FoundClients: func() []string { return fake.found },
		SignIn:       fake.signIn,
		OpenLink: func(url string) error {
			fake.opened = append(fake.opened, url)
			return nil
		},
		PickFolder: func() (string, error) { return "", desktop.ErrCancelled },
		CheckLocalPath: func(string) error {
			if fake.overlap {
				return drives.ErrOverlap
			}
			return nil
		},
		Roots: func(context.Context, string) ([]api.Folder, error) {
			return []api.Folder{{ID: testRootID, Name: testRootName}, {ID: "shared-id", Name: "Team"}}, nil
		},
		Folders:  func(context.Context, string, string) ([]api.Folder, error) { return nil, nil },
		Preview:  fake.preview,
		FreeName: func(wanted string) string { return wanted },
		AddDrive: func(request drives.NewDrive) (drives.Drive, error) {
			fake.added = append(fake.added, request)
			return drives.Drive{ID: "drive-1", Name: request.Name}, nil
		},
		ChangeFolders: func(request drives.NewDrive) error {
			fake.changed = append(fake.changed, request)
			return nil
		},
		CanAutostart: true,
		Autostart:    true,
	}
	return fake, actions
}

func (fake *fakeSetup) signIn(ctx context.Context, client api.ClientFile, _ func(string)) (drives.Account, error) {
	if fake.blockSignIn {
		<-ctx.Done()
		fake.signInCanceled = true
		return drives.Account{}, ctx.Err()
	}
	fake.signInClientIDs = append(fake.signInClientIDs, client.ClientID)
	return fake.accountFor[client.ClientID], nil
}

func (fake *fakeSetup) preview(context.Context, drives.NewDrive) (daemon.Plan, error) {
	fake.previews++
	if fake.previews <= fake.previewFailures {
		return daemon.Plan{}, errors.New("offline")
	}
	return daemon.Plan{Uploads: 2}, nil
}

// ============================
// Helpers
// ============================

func settle(t *testing.T, model *setupModel, cmd tea.Cmd) tea.Cmd {
	t.Helper()
	if cmd == nil {
		return nil
	}
	message := cmd()
	if batch, ok := message.(tea.BatchMsg); ok {
		message = batch[0]()
	}
	if message == nil {
		return nil
	}
	_, next := model.Update(message)
	return next
}

func press(model *setupModel, key tea.KeyMsg) tea.Cmd {
	_, cmd := model.Update(key)
	return cmd
}

func enterKey(model *setupModel) tea.Cmd {
	return press(model, tea.KeyMsg{Type: tea.KeyEnter})
}

func paste(model *setupModel, text string) tea.Cmd {
	return press(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
}

func typeKeys(model *setupModel, text string) {
	for _, char := range text {
		press(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{char}})
	}
}

func assertScreen(t *testing.T, model *setupModel, want setupScreen) {
	t.Helper()
	if model.screen != want {
		t.Fatalf("screen %d, want %d (error %q)", model.screen, want, model.err)
	}
}

func writeClientFile(t *testing.T, name, clientID string) string {
	t.Helper()
	content := fmt.Sprintf(`{"installed":{"client_id":%q,"client_secret":"secret","project_id":"project"}}`, clientID)
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func quoteAll(paths ...string) string {
	quoted := make([]string, 0, len(paths))
	for _, path := range paths {
		quoted = append(quoted, `"`+path+`"`)
	}
	return strings.Join(quoted, "\n")
}

func reachCheck(t *testing.T, model *setupModel) tea.Cmd {
	t.Helper()
	assertScreen(t, model, screenAccounts)
	enterKey(model)
	assertScreen(t, model, screenLocalFolder)
	paste(model, t.TempDir())
	loadCmd := settle(t, model, enterKey(model))
	settle(t, model, loadCmd)
	assertScreen(t, model, screenDriveFolder)
	enterKey(model)
	assertScreen(t, model, screenDriveName)
	cmd := enterKey(model)
	assertScreen(t, model, screenCheck)
	return cmd
}

// ============================
// Tests
// ============================

func TestSetupFromDroppedClientToAddDrive(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.accountFor["id-1"] = drives.Account{ID: testAccountID, Email: testAccountMail}
	model := newSetupModel(context.Background(), actions)
	local := t.TempDir()

	settle(t, model, settle(t, model, paste(model, writeClientFile(t, "client.json", "id-1"))))
	assertScreen(t, model, screenSignedIn)
	enterKey(model)
	assertScreen(t, model, screenLocalFolder)

	paste(model, local)
	settle(t, model, settle(t, model, enterKey(model)))
	assertScreen(t, model, screenDriveFolder)
	if model.choices.labels[0] != everythingLabel {
		t.Fatalf("first row %q", model.choices.labels[0])
	}
	enterKey(model)
	if model.input.value != testRootName {
		t.Fatalf("name %q", model.input.value)
	}
	preview := enterKey(model)
	assertScreen(t, model, screenCheck)
	settle(t, model, preview)
	if len(fake.added) != 0 {
		t.Fatal("AddDrive ran before the confirming enter")
	}
	settle(t, model, enterKey(model))
	assertScreen(t, model, screenDone)

	want := drives.NewDrive{Name: testRootName, AccountID: testAccountID, RemoteFolderID: testRootID, RemotePath: testRootName, LocalPath: local}
	if len(fake.added) != 1 || fake.added[0] != want {
		t.Fatalf("AddDrive got %+v, want %+v", fake.added, want)
	}
}

func TestTwoDroppedClientsGiveTwoAccounts(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.accountFor["id-1"] = drives.Account{ID: "acc-1", Email: "one@example.com"}
	fake.accountFor["id-2"] = drives.Account{ID: "acc-2", Email: "two@example.com"}
	model := newSetupModel(context.Background(), actions)
	files := quoteAll(writeClientFile(t, "one.json", "id-1"), writeClientFile(t, "two.json", "id-2"))

	next := settle(t, model, paste(model, files))
	assertScreen(t, model, screenSignIn)
	if !strings.Contains(model.View(), "Account 1 of 2") {
		t.Fatal("first sign-in does not show its position")
	}
	next = settle(t, model, next)
	if !strings.Contains(model.View(), "Account 2 of 2") {
		t.Fatal("second sign-in does not show its position")
	}
	settle(t, model, next)
	assertScreen(t, model, screenSignedIn)
	if len(model.accounts) != 2 {
		t.Fatalf("accounts %d, want 2", len(model.accounts))
	}
	enterKey(model)
	assertScreen(t, model, screenAccountChoice)
}

func TestBadClientFileShowsItsNameAndGoodOneGoesOn(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.accountFor["id-1"] = drives.Account{ID: testAccountID, Email: testAccountMail}
	model := newSetupModel(context.Background(), actions)
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}

	next := settle(t, model, paste(model, quoteAll(bad, writeClientFile(t, "good.json", "id-1"))))
	assertScreen(t, model, screenSignIn)
	if !strings.Contains(model.err, "bad.json: ") {
		t.Fatalf("error %q does not name the bad file", model.err)
	}
	runBefore := model.run
	enterKey(model)
	if model.run != runBefore {
		t.Fatal("enter restarted a sign-in that still runs")
	}
	settle(t, model, next)
	assertScreen(t, model, screenSignedIn)
}

func TestPageDigitsOpenPagesOnlyWhenInputIsEmpty(t *testing.T) {
	fake, actions := newFakeSetup()
	model := newSetupModel(context.Background(), actions)

	settle(t, model, press(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}}))
	if len(fake.opened) != 1 || fake.opened[0] != clientPages[0].url {
		t.Fatalf("opened %v, want the first page", fake.opened)
	}
	typed := `C:\v2\1.json`
	typeKeys(model, typed)
	if model.input.value != typed {
		t.Fatalf("input %q, want %q", model.input.value, typed)
	}
	if len(fake.opened) != 1 {
		t.Fatalf("digits in a typed path opened pages: %v", fake.opened)
	}
}

func runBatch(model *setupModel, cmd tea.Cmd) {
	message := cmd()
	batch, ok := message.(tea.BatchMsg)
	if !ok {
		model.Update(message)
		return
	}
	for _, part := range batch {
		model.Update(part())
	}
}

func TestPagesOpenOneAtATime(t *testing.T) {
	fake, actions := newFakeSetup()
	model := newSetupModel(context.Background(), actions)
	runBatch(model, model.start)
	for index, page := range clientPages {
		if len(fake.opened) != index+1 || fake.opened[index] != page.url {
			t.Fatalf("opened %v, want page %d last", fake.opened, index+1)
		}
		if index == 0 {
			t.Log("\n" + model.View())
		}
		settle(t, model, enterKey(model))
	}
	if len(fake.opened) != len(clientPages) || model.err != noClientFile {
		t.Fatalf("after the last page: opened %d, error %q", len(fake.opened), model.err)
	}
	runBatch(model, model.enter(screenClients))
	if len(fake.opened) != len(clientPages) {
		t.Fatal("coming back to the step opened page 1 again")
	}
}

func TestEnterUsesTheDownloadedFileBeforeTheNextPage(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.found = []string{writeClientFile(t, "client.json", "id-1")}
	model := newSetupModel(context.Background(), actions)
	runBatch(model, model.start)
	settle(t, model, enterKey(model))
	assertScreen(t, model, screenSignIn)
	if len(fake.opened) != 1 {
		t.Fatalf("opened %v, want only page 1", fake.opened)
	}
}

func TestPageThatFailedToOpenIsOfferedAgain(t *testing.T) {
	_, actions := newFakeSetup()
	actions.OpenLink = func(string) error { return errors.New("no browser") }
	model := newSetupModel(context.Background(), actions)
	runBatch(model, model.start)
	if model.err != "no browser" || model.nextPage() != 0 {
		t.Fatalf("error %q, next page %d", model.err, model.nextPage())
	}
}

func TestEscDuringSignInCancelsAndLateResultIsIgnored(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.blockSignIn = true
	model := newSetupModel(context.Background(), actions)

	next := settle(t, model, paste(model, writeClientFile(t, "client.json", "id-1")))
	batch, ok := next().(tea.BatchMsg)
	if !ok {
		t.Fatal("sign-in did not start")
	}
	late := make(chan tea.Msg, 1)
	go func() { late <- batch[0]() }()

	press(model, tea.KeyMsg{Type: tea.KeyEsc})
	assertScreen(t, model, screenClients)
	stale := <-late
	model.Update(stale)
	assertScreen(t, model, screenClients)
	if !fake.signInCanceled || model.err != "" || len(model.accounts) != 0 {
		t.Fatalf("canceled %v, error %q, accounts %d", fake.signInCanceled, model.err, len(model.accounts))
	}
}

func TestOverlapStaysOnLocalFolder(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.overlap = true
	actions.Accounts = []drives.Account{{ID: testAccountID, Email: testAccountMail}}
	model := newSetupModel(context.Background(), actions)

	enterKey(model)
	paste(model, t.TempDir())
	settle(t, model, enterKey(model))
	assertScreen(t, model, screenLocalFolder)
	if model.err != drives.ErrOverlap.Error() {
		t.Fatalf("error %q, want the overlap error", model.err)
	}
}

func TestPreviewErrorOffersRetry(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.previewFailures = 1
	actions.Accounts = []drives.Account{{ID: testAccountID, Email: testAccountMail}}
	model := newSetupModel(context.Background(), actions)

	settle(t, model, reachCheck(t, model))
	if model.err != "offline" || !model.previewFailed {
		t.Fatalf("error %q, previewFailed %v", model.err, model.previewFailed)
	}
	settle(t, model, enterKey(model))
	if fake.previews != 2 || model.err != "" || model.plan.Uploads != 2 {
		t.Fatalf("retry: previews %d, error %q, plan %+v", fake.previews, model.err, model.plan)
	}
}

func TestChangeFoldersSavesOnceAndNeverAdds(t *testing.T) {
	fake, actions := newFakeSetup()
	local := t.TempDir()
	actions.Task = TaskChangeFolders
	actions.Accounts = []drives.Account{{ID: testAccountID, Email: testAccountMail}}
	actions.Drive = drives.Drive{ID: "drive-1", Name: "Photos", AccountID: testAccountID}
	actions.LocalPath = local
	model := newSetupModel(context.Background(), actions)
	assertScreen(t, model, screenLocalFolder)

	settle(t, model, settle(t, model, enterKey(model)))
	assertScreen(t, model, screenDriveFolder)
	preview := enterKey(model)
	assertScreen(t, model, screenCheck)
	settle(t, model, preview)
	settle(t, model, enterKey(model))

	want := drives.NewDrive{Name: "Photos", AccountID: testAccountID, RemoteFolderID: testRootID, RemotePath: testRootName, LocalPath: local}
	if len(fake.changed) != 1 || fake.changed[0] != want {
		t.Fatalf("ChangeFolders got %+v, want %+v", fake.changed, want)
	}
	if len(fake.added) != 0 {
		t.Fatal("AddDrive ran for a change of folders")
	}
	if result := model.result(); !result.Finished || len(result.Added) != 0 {
		t.Fatalf("result %+v", result)
	}
}

func TestEscOnFirstChangeFoldersScreenEndsUnfinished(t *testing.T) {
	fake, actions := newFakeSetup()
	actions.Task = TaskChangeFolders
	actions.Drive = drives.Drive{ID: "drive-1", Name: "Photos"}
	actions.LocalPath = t.TempDir()
	model := newSetupModel(context.Background(), actions)
	press(model, tea.KeyMsg{Type: tea.KeyEsc})
	if model.result().Finished || len(fake.changed) != 0 {
		t.Fatalf("finished %v, changed %d", model.result().Finished, len(fake.changed))
	}
}

func TestReconnectEndsAfterOneSignIn(t *testing.T) {
	fake, actions := newFakeSetup()
	fake.accountFor["id-1"] = drives.Account{ID: testAccountID, Email: testAccountMail}
	actions.Task = TaskReconnect
	actions.Client = api.ClientFile{Content: []byte("{}"), ClientID: "id-1"}
	model := newSetupModel(context.Background(), actions)

	settle(t, model, model.start)
	if len(fake.signInClientIDs) != 1 {
		t.Fatalf("sign-ins %v, want one", fake.signInClientIDs)
	}
	if result := model.result(); !result.Finished || len(result.Added) != 0 {
		t.Fatalf("result %+v", result)
	}
}

func TestAutostartDefaultAndToggle(t *testing.T) {
	fake, actions := newFakeSetup()
	actions.Accounts = []drives.Account{{ID: testAccountID, Email: testAccountMail}}
	model := newSetupModel(context.Background(), actions)

	settle(t, model, reachCheck(t, model))
	settle(t, model, enterKey(model))
	assertScreen(t, model, screenDone)
	if len(fake.added) != 1 || !model.result().Autostart {
		t.Fatalf("added %d, autostart %v", len(fake.added), model.result().Autostart)
	}

	press(model, tea.KeyMsg{Type: tea.KeyDown})
	press(model, tea.KeyMsg{Type: tea.KeyDown})
	press(model, tea.KeyMsg{Type: tea.KeySpace})
	if model.result().Autostart {
		t.Fatal("space did not turn autostart off")
	}
	press(model, tea.KeyMsg{Type: tea.KeyUp})
	press(model, tea.KeyMsg{Type: tea.KeyUp})
	press(model, tea.KeyMsg{Type: tea.KeyEnter})
	result := model.result()
	if !result.Finished || result.Autostart || len(result.Added) != 1 {
		t.Fatalf("result %+v", result)
	}
}

func TestClientStepShowsEveryLinkInASmallWindow(t *testing.T) {
	_, actions := newFakeSetup()
	model := newSetupModel(context.Background(), actions)
	model.found = []string{strings.Repeat("client_secret", 10) + ".json"}
	model.err = noClientFile
	view := model.View()
	for _, page := range clientPages {
		if !strings.Contains(view, page.url) {
			t.Errorf("the link %s is missing or broken across lines", page.url)
		}
	}
	if width, height := lipgloss.Size(view); width > setupDefaultWidth || height > setupDefaultHeight {
		t.Fatalf("the step needs %dx%d, more than %dx%d", width, height, setupDefaultWidth, setupDefaultHeight)
	}
	t.Log("\n" + view)
}
