package tray

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/supervisor"
)

func drive(name string, status appstate.Status) supervisor.DriveStatus {
	return supervisor.DriveStatus{Drive: drives.Drive{ID: name, Name: name}, Status: status}
}

func TestMoodOf(t *testing.T) {
	tests := []struct {
		name   string
		status appstate.Status
		want   mood
	}{
		{"idle", appstate.Status{State: appstate.StateIdle}, moodIdle},
		{"paused", appstate.Status{State: appstate.StateIdle, Paused: true}, moodPaused},
		{"syncing", appstate.Status{State: appstate.StateSyncing}, moodSyncing},
		{"starting", appstate.Status{State: appstate.StateStarting}, moodSyncing},
		{"error", appstate.Status{State: appstate.StateError}, moodProblem},
		{"update required", appstate.Status{State: appstate.StateUpdateRequired}, moodProblem},
		{"stopped", appstate.Status{State: appstate.StateStopped}, moodProblem},
		{"error wins over paused", appstate.Status{State: appstate.StateError, Paused: true}, moodProblem},
		{"update required wins over paused", appstate.Status{State: appstate.StateUpdateRequired, Paused: true}, moodProblem},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := moodOf(tc.status); got != tc.want {
				t.Errorf("moodOf = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestWorstMood(t *testing.T) {
	idle := appstate.Status{State: appstate.StateIdle}
	paused := appstate.Status{State: appstate.StateIdle, Paused: true}
	syncing := appstate.Status{State: appstate.StateSyncing}
	tests := []struct {
		name     string
		statuses []supervisor.DriveStatus
		want     mood
	}{
		{"no drives", nil, moodIdle},
		{"all idle", []supervisor.DriveStatus{drive("a", idle)}, moodIdle},
		{"paused and syncing", []supervisor.DriveStatus{drive("a", paused), drive("b", syncing), drive("c", idle)}, moodSyncing},
		{"problem beats all", []supervisor.DriveStatus{drive("a", syncing), drive("b", appstate.Status{State: appstate.StateError})}, moodProblem},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := worstMood(tc.statuses); got != tc.want {
				t.Errorf("worstMood = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestDescribe(t *testing.T) {
	tests := []struct {
		name   string
		status appstate.Status
		want   string
	}{
		{"idle", appstate.Status{State: appstate.StateIdle}, "Up to date"},
		{"syncing without tasks", appstate.Status{State: appstate.StateSyncing}, "Syncing"},
		{"syncing with tasks", appstate.Status{State: appstate.StateSyncing, CompletedTasks: 3, TaskCount: 10}, "Syncing 3 of 10"},
		{"starting", appstate.Status{State: appstate.StateStarting}, "Starting"},
		{"paused", appstate.Status{State: appstate.StateIdle, Paused: true}, "Paused"},
		{"update required", appstate.Status{State: appstate.StateUpdateRequired}, "Needs an update"},
		{"error", appstate.Status{State: appstate.StateError, LastError: "disk full"}, "Problem: disk full"},
		{"stopped", appstate.Status{State: appstate.StateStopped}, "Stopped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := describe(tc.status); got != tc.want {
				t.Errorf("describe = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDescribeCutsLongError(t *testing.T) {
	long := strings.Repeat("a", 100)
	got := describe(appstate.Status{State: appstate.StateError, LastError: long})
	text := strings.TrimPrefix(got, "Problem: ")
	if n := utf8.RuneCountInString(text); n != problemTextLimit {
		t.Errorf("error text has %d runes, want %d: %q", n, problemTextLimit, text)
	}
	if !strings.HasSuffix(text, ellipsis) {
		t.Errorf("cut error text %q does not end with an ellipsis", text)
	}
}

func TestCutDoesNotSplitThai(t *testing.T) {
	text := strings.Repeat("กิ", 40)
	got := cut(text, problemTextLimit)
	kept := strings.TrimSuffix(got, ellipsis)
	if n := utf8.RuneCountInString(got); n > problemTextLimit {
		t.Errorf("cut has %d runes, limit %d", n, problemTextLimit)
	}
	if !strings.HasPrefix(text, kept) {
		t.Fatalf("cut %q is not a prefix of the input", got)
	}
	next := []rune(text)[utf8.RuneCountInString(kept)]
	if isCombining(next) {
		t.Errorf("cut left a vowel or tone mark %U without its letter", next)
	}
}

func TestTooltip(t *testing.T) {
	idle := appstate.Status{State: appstate.StateIdle}
	paused := appstate.Status{State: appstate.StateIdle, Paused: true}
	tests := []struct {
		name     string
		statuses []supervisor.DriveStatus
		want     string
	}{
		{"no drives", nil, "gdrive-bisync: no drive set up yet"},
		{"two drives", []supervisor.DriveStatus{drive("A", idle), drive("B", paused)}, "gdrive-bisync\nA: Up to date\nB: Paused"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tooltip(tc.statuses); got != tc.want {
				t.Errorf("tooltip = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTooltipLimit(t *testing.T) {
	var statuses []supervisor.DriveStatus
	for range 20 {
		statuses = append(statuses, drive(strings.Repeat("n", 30), appstate.Status{State: appstate.StateIdle}))
	}
	got := tooltip(statuses)
	if n := utf8.RuneCountInString(got); n > tooltipLimit {
		t.Errorf("tooltip has %d runes, limit %d", n, tooltipLimit)
	}
	if !strings.HasSuffix(got, ellipsis) {
		t.Errorf("long tooltip %q does not end with an ellipsis", got)
	}
}
