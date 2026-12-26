package daemon

import (
	"sync"
	"time"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

// reporter keeps the status file up to date for the dashboard and the tray.
type reporter struct {
	paths         appstate.Paths
	updateMessage func() string

	mu     sync.Mutex
	status appstate.Status
}

func newReporter(paths appstate.Paths, updateMessage func() string, initial appstate.Status) *reporter {
	return &reporter{paths: paths, updateMessage: updateMessage, status: initial}
}

func (reporter *reporter) write(change func(status *appstate.Status)) {
	reporter.mu.Lock()
	defer reporter.mu.Unlock()
	change(&reporter.status)
	reporter.status.Paused = appstate.IsPaused(reporter.paths.PauseFile)
	reporter.status.UpdateMessage = reporter.updateMessage()
	if err := appstate.WriteStatus(reporter.paths.StatusFile, reporter.status); err != nil {
		logger.Warn("Failed to write runtime status", "error", err)
	}
}

func (reporter *reporter) refresh() {
	reporter.write(func(*appstate.Status) {})
}

func (reporter *reporter) setState(state string) {
	reporter.write(func(status *appstate.Status) { status.State = state })
}

func (reporter *reporter) syncStarted(dryRun bool) {
	reporter.write(func(status *appstate.Status) {
		status.State = appstate.StateSyncing
		status.LastSyncStarted = time.Now()
		status.LastError = ""
		status.CompletedTasks = 0
		status.FailedTasks = 0
		status.CurrentOperation = "Planning sync"
		status.DryRun = dryRun
	})
}

func (reporter *reporter) planned(tasks []types.SyncTask) {
	plan := CountTasks(tasks)
	reporter.write(func(status *appstate.Status) {
		status.TaskCount = len(tasks)
		status.Uploads = plan.Uploads
		status.Downloads = plan.Downloads
		status.Deletions = plan.Deletions
		status.Folders = plan.Folders
		status.Moves = plan.Moves
	})
}

func (reporter *reporter) taskFinished(task types.SyncTask, taskErr error) {
	reporter.write(func(status *appstate.Status) {
		status.CompletedTasks++
		status.CurrentOperation = task.Action.String()
		if taskErr != nil {
			status.FailedTasks++
		}
	})
}

func (reporter *reporter) syncFinished(syncErr error) {
	reporter.write(func(status *appstate.Status) {
		status.LastSyncFinished = time.Now()
		status.CurrentOperation = ""
		status.DryRun = false
		if syncErr == nil {
			status.State = appstate.StateIdle
			status.CompletedTasks = status.TaskCount
			return
		}
		status.State = appstate.StateError
		status.LastError = syncErr.Error()
		if status.FailedTasks == 0 {
			status.FailedTasks = 1
		}
	})
}
