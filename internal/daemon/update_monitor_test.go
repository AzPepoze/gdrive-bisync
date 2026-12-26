package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gdrive-bisync/internal/services/notifier"
	"gdrive-bisync/internal/update"
)

func monitorWithRelease(t *testing.T, current, latest string, publishedAt time.Time) *updateMonitor {
	t.Helper()
	previous := update.Version
	update.Version = current
	t.Cleanup(func() { update.Version = previous })

	statePath := filepath.Join(t.TempDir(), "update.json")
	encoded, err := json.Marshal(update.State{Latest: latest, PublishedAt: publishedAt})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	return newUpdateMonitor(statePath, notifier.New(false, 0))
}

func TestUpdateMonitorBlocksOnlyAfterTheGracePeriod(t *testing.T) {
	cases := []struct {
		name, current string
		age           time.Duration
		wantBlocked   bool
		wantMessage   string
	}{
		{"current version", "0.2.0", 48 * time.Hour, false, ""},
		{"new release", "0.1.0", time.Hour, false, "is available"},
		{"release older than a day", "0.1.0", 25 * time.Hour, true, "is required"},
		{"development build", "", 48 * time.Hour, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			monitor := monitorWithRelease(t, tc.current, "v0.2.0", time.Now().Add(-tc.age))
			if monitor.blocked() != tc.wantBlocked {
				t.Fatalf("blocked = %v, want %v", monitor.blocked(), tc.wantBlocked)
			}
			message := monitor.message()
			if (message == "") != (tc.wantMessage == "") || !strings.Contains(message, tc.wantMessage) {
				t.Fatalf("message = %q, want it to contain %q", message, tc.wantMessage)
			}
		})
	}
}

func TestReplacedBinaryOutsideSystemdAsksForARestart(t *testing.T) {
	t.Setenv("SYSTEMD_EXEC_PID", "")
	monitor := monitorWithRelease(t, "0.1.0", "v0.1.0", time.Now())
	monitor.handleReplacedBinary(func() { t.Fatal("must not restart outside systemd") })
	if monitor.message() != restartMessage {
		t.Fatalf("message = %q", monitor.message())
	}
}
