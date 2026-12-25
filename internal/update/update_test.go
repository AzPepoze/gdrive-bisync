package update

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func TestParseVersionReadsMajorMinorPatch(t *testing.T) {
	cases := map[string][3]int{
		"0.1.6":              {0, 1, 6},
		"v0.1.6":             {0, 1, 6},
		"v0.1.6-33-g84b3c77": {0, 1, 6},
		"0.1.6.r33.g84b3c77": {0, 1, 6},
		"1.10.12":            {1, 10, 12},
	}
	for raw, expected := range cases {
		parsed, ok := parseVersion(raw)
		if !ok || parsed != expected {
			t.Fatalf("parseVersion(%q) = %v, %v; want %v", raw, parsed, ok, expected)
		}
	}
}

func TestParseVersionRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "dev", "1.2", "1.2.x", "1..3", "-1.2.3", "+1.2.3", "a.b.c"} {
		if _, ok := parseVersion(raw); ok {
			t.Fatalf("parseVersion(%q) accepted invalid input", raw)
		}
	}
}

func TestStateOutdatedComparesNumerically(t *testing.T) {
	state := State{Latest: "v0.1.10"}
	if !state.Outdated("0.1.9") {
		t.Fatal("0.1.9 should be outdated against 0.1.10")
	}
	if state.Outdated("0.1.10") || state.Outdated("0.2.0") {
		t.Fatal("same or newer version should not be outdated")
	}
	if state.Outdated("garbage") {
		t.Fatal("unparsable current version should not be outdated")
	}
}

func TestZeroStateIsNeverOutdated(t *testing.T) {
	var state State
	if state.Outdated("0.1.0") || state.Blocked("0.1.0", time.Now()) {
		t.Fatal("zero state must never block")
	}
}

func TestBlockedStartsAfterGracePeriod(t *testing.T) {
	published := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	state := State{Latest: "0.1.7", PublishedAt: published}

	if state.BlockAt() != published.Add(GracePeriod) {
		t.Fatalf("BlockAt = %v", state.BlockAt())
	}
	if state.Blocked("0.1.6", published.Add(GracePeriod-time.Second)) {
		t.Fatal("blocked before the grace period ended")
	}
	if !state.Blocked("0.1.6", published.Add(GracePeriod)) {
		t.Fatal("not blocked at the end of the grace period")
	}
	if state.Blocked("0.1.7", published.Add(2*GracePeriod)) {
		t.Fatal("current version must never be blocked")
	}
}

func TestMessageForAvailableAndRequiredUpdate(t *testing.T) {
	published := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	state := State{Latest: "v0.1.7", PublishedAt: published}

	blockTime := state.BlockAt().Local().Format("2006-01-02 15:04")
	wantAvailable := "Version 0.1.7 is available. Syncing stops on " + blockTime + " until you update: " + ReleasePageURL
	if got := Message(state, false); got != wantAvailable {
		t.Fatalf("available message = %q, want %q", got, wantAvailable)
	}

	wantRequired := "Version 0.1.7 is required. Syncing is stopped until you update: " + ReleasePageURL
	if got := Message(state, true); got != wantRequired {
		t.Fatalf("required message = %q, want %q", got, wantRequired)
	}
}

func TestRunBySystemdMatchesOnlyOwnPID(t *testing.T) {
	t.Setenv(systemdPIDVariable, "")
	if RunBySystemd() {
		t.Fatal("empty SYSTEMD_EXEC_PID must not match")
	}

	t.Setenv(systemdPIDVariable, strconv.Itoa(os.Getpid()+1))
	if RunBySystemd() {
		t.Fatal("another PID must not match")
	}

	t.Setenv(systemdPIDVariable, strconv.Itoa(os.Getpid()))
	if !RunBySystemd() {
		t.Fatal("own PID should be reported as started by systemd")
	}
}
