package daemon

import (
	"context"
	"os"
	"sync/atomic"
	"time"

	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/services/notifier"
	"gdrive-bisync/internal/update"
)

const (
	updatePollInterval       = time.Minute
	failedCheckRetryInterval = 10 * time.Minute
	restartMessage           = "A new version is installed. Restart gdrive-bisync to use it."
)

// updateMonitor checks for new releases and notices when this program's file was replaced.
type updateMonitor struct {
	checker      *update.Checker
	binary       *update.BinaryWatcher
	notifier     *notifier.Notifier
	nextCheck    time.Time
	needsRestart atomic.Bool
}

func newUpdateMonitor(statePath string, desktopNotifier *notifier.Notifier) *updateMonitor {
	return &updateMonitor{
		checker:  update.NewChecker(statePath),
		binary:   watchOwnBinary(),
		notifier: desktopNotifier,
	}
}

func watchOwnBinary() *update.BinaryWatcher {
	path, err := os.Executable()
	if err != nil {
		logger.Warn("Failed to find the program file, updates need a manual restart", "error", err)
		return nil
	}
	watcher, err := update.NewBinaryWatcher(path)
	if err != nil {
		logger.Warn("Failed to read the program file, updates need a manual restart", "error", err)
		return nil
	}
	return watcher
}

func (monitor *updateMonitor) blocked() bool {
	return monitor.checker.Blocked()
}

func (monitor *updateMonitor) message() string {
	if monitor.needsRestart.Load() {
		return restartMessage
	}
	if !monitor.checker.Outdated() {
		return ""
	}
	return update.Message(monitor.checker.State(), monitor.blocked())
}

func (monitor *updateMonitor) check(ctx context.Context) {
	interval := update.CheckInterval
	if err := monitor.checker.Check(ctx); err != nil {
		logger.Warn("Failed to check for a new version", "error", err)
		interval = failedCheckRetryInterval
	}
	monitor.nextCheck = time.Now().Add(interval)
	monitor.announce()
}

func (monitor *updateMonitor) announce() {
	message := monitor.message()
	if message == "" {
		return
	}
	logger.Warn(message)
	if monitor.blocked() {
		monitor.notifier.Notify("update-required", "gdrive-bisync must be updated", message)
		return
	}
	monitor.notifier.Notify("update-available", "gdrive-bisync update available", message)
}

// run returns when ctx ends. restart is called once, when systemd can start the new version.
func (monitor *updateMonitor) run(ctx context.Context, refreshStatus, restart func()) {
	ticker := time.NewTicker(updatePollInterval)
	defer ticker.Stop()
	wasBlocked := monitor.blocked()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if time.Now().After(monitor.nextCheck) {
			monitor.check(ctx)
		} else if monitor.blocked() && !wasBlocked {
			monitor.announce()
		}
		wasBlocked = monitor.blocked()

		if monitor.binary != nil && !monitor.needsRestart.Load() && monitor.binary.Replaced() {
			monitor.handleReplacedBinary(restart)
		}
		refreshStatus()
	}
}

func (monitor *updateMonitor) handleReplacedBinary(restart func()) {
	if update.RunBySystemd() {
		logger.Info("The program was updated, restarting")
		restart()
	}
	monitor.needsRestart.Store(true)
	logger.Warn(restartMessage)
	monitor.notifier.Notify("update-restart", "gdrive-bisync was updated", restartMessage)
}
