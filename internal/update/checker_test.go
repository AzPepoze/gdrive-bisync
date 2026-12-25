package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

type fakeGitHub struct {
	mu        sync.Mutex
	status    int
	body      string
	hits      int
	userAgent string
	accept    string
}

func (fake *fakeGitHub) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.hits++
	fake.userAgent = request.Header.Get("User-Agent")
	fake.accept = request.Header.Get("Accept")
	writer.WriteHeader(fake.status)
	_, _ = writer.Write([]byte(fake.body))
}

func (fake *fakeGitHub) respond(status int, body string) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.status = status
	fake.body = body
}

func (fake *fakeGitHub) requestCount() int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return fake.hits
}

func newFakeGitHub(t *testing.T, status int, body string) (*fakeGitHub, *httptest.Server) {
	t.Helper()
	fake := &fakeGitHub{status: status, body: body}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, server
}

func releaseJSON(tag string, published time.Time) string {
	return fmt.Sprintf(`{"tag_name":%q,"published_at":%q}`, tag, published.Format(time.RFC3339))
}

func sameState(left State, right State) bool {
	return left.Latest == right.Latest && left.PublishedAt.Equal(right.PublishedAt) && left.CheckedAt.Equal(right.CheckedAt)
}

func statePathIn(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "update-state.json")
}

func newTestChecker(statePath string, url string, current string, now *time.Time) *Checker {
	return newChecker(statePath, url, current, &http.Client{Timeout: requestTimeout}, func() time.Time { return *now })
}

func TestCheckComparesReleaseWithCurrentVersion(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		current  string
		tag      string
		outdated bool
	}{
		{"older release than current", "0.1.6", "v0.1.5", false},
		{"same version", "0.1.6", "v0.1.6", false},
		{"newer release", "0.1.6", "v0.1.7", true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, server := newFakeGitHub(t, http.StatusOK, releaseJSON(testCase.tag, published))
			now := published
			checker := newTestChecker(statePathIn(t), server.URL, testCase.current, &now)

			if err := checker.Check(context.Background()); err != nil {
				t.Fatalf("check: %v", err)
			}
			if checker.Outdated() != testCase.outdated {
				t.Fatalf("Outdated() = %v, want %v", checker.Outdated(), testCase.outdated)
			}
		})
	}
}

func TestBlockedOnlyAfterGracePeriod(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.7", published))
	now := published.Add(GracePeriod - time.Hour)
	checker := newTestChecker(statePathIn(t), server.URL, "0.1.6", &now)
	if err := checker.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}

	if checker.Blocked() {
		t.Fatal("blocked one hour before the grace period ends")
	}
	now = published.Add(GracePeriod)
	if !checker.Blocked() {
		t.Fatal("not blocked after the grace period")
	}
}

func TestFailedCheckKeepsPreviousState(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"server error", http.StatusInternalServerError, ""},
		{"bad json", http.StatusOK, "{not json"},
		{"tag is not a version", http.StatusOK, releaseJSON("nightly", published)},
		{"zero published_at", http.StatusOK, `{"tag_name":"v0.1.8"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fake, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.7", published))
			now := published
			checker := newTestChecker(statePathIn(t), server.URL, "0.1.6", &now)
			if err := checker.Check(context.Background()); err != nil {
				t.Fatalf("first check: %v", err)
			}
			before := checker.State()

			fake.respond(testCase.status, testCase.body)
			if err := checker.Check(context.Background()); err == nil {
				t.Fatal("expected check to fail")
			}
			if !sameState(checker.State(), before) {
				t.Fatalf("state changed after failed check: %+v", checker.State())
			}
		})
	}
}

func TestOfflineCheckKeepsPreviousState(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.7", published))
	now := published
	checker := newTestChecker(statePathIn(t), server.URL, "0.1.6", &now)
	if err := checker.Check(context.Background()); err != nil {
		t.Fatalf("first check: %v", err)
	}
	before := checker.State()

	server.Close()
	if err := checker.Check(context.Background()); err == nil {
		t.Fatal("expected offline check to fail")
	}
	if !sameState(checker.State(), before) {
		t.Fatalf("state changed while offline: %+v", checker.State())
	}
}

func TestStateReloadsFromDisk(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.7", published))
	statePath := statePathIn(t)
	now := published
	checker := newTestChecker(statePath, server.URL, "0.1.6", &now)
	if err := checker.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}

	reloaded := newTestChecker(statePath, "http://127.0.0.1:1", "0.1.6", &now)
	if !sameState(reloaded.State(), checker.State()) {
		t.Fatalf("reloaded %+v, want %+v", reloaded.State(), checker.State())
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(statePath)
		if err != nil {
			t.Fatalf("stat state file: %v", err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("state file mode = %v, want 0600", info.Mode().Perm())
		}
	}
}

func TestMissingOrCorruptStateFileLoadsAsZero(t *testing.T) {
	now := time.Now()
	missing := newTestChecker(statePathIn(t), "http://127.0.0.1:1", "0.1.6", &now)
	if missing.State() != (State{}) {
		t.Fatalf("missing file loaded %+v", missing.State())
	}

	statePath := statePathIn(t)
	if err := os.WriteFile(statePath, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	corrupt := newTestChecker(statePath, "http://127.0.0.1:1", "0.1.6", &now)
	if corrupt.State() != (State{}) {
		t.Fatalf("corrupt file loaded %+v", corrupt.State())
	}
}

func TestCheckSendsGitHubHeaders(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fake, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.6", published))
	now := published
	checker := newTestChecker(statePathIn(t), server.URL, "0.1.6", &now)
	if err := checker.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.userAgent != "gdrive-bisync" || fake.accept != "application/vnd.github+json" {
		t.Fatalf("headers user-agent=%q accept=%q", fake.userAgent, fake.accept)
	}
}

func TestGitDescribeVersionIsCompared(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	_, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.7", published))
	now := published
	checker := newTestChecker(statePathIn(t), server.URL, "0.1.6.r33.g84b3c77", &now)
	if err := checker.Check(context.Background()); err != nil {
		t.Fatalf("check: %v", err)
	}
	if !checker.Outdated() {
		t.Fatal("git describe build 0.1.6.r33 should be outdated against 0.1.7")
	}
}

func TestVersionlessBuildMakesNoRequest(t *testing.T) {
	published := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	fake, server := newFakeGitHub(t, http.StatusOK, releaseJSON("v0.1.7", published))
	now := published
	checker := newTestChecker(statePathIn(t), server.URL, "", &now)

	if err := checker.Check(context.Background()); err != nil {
		t.Fatalf("check without version: %v", err)
	}
	if count := fake.requestCount(); count != 0 {
		t.Fatalf("expected no request, got %d", count)
	}
}
