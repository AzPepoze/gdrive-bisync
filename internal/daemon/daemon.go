// Package daemon keeps one drive in sync until its context ends.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/core"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/services/notifier"
	"gdrive-bisync/internal/store"
	"gdrive-bisync/internal/types"
	"gdrive-bisync/internal/update"
	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const (
	controlPollInterval = 500 * time.Millisecond
	lockWait            = 3 * time.Second
	lockRetryDelay      = 100 * time.Millisecond
	timeLayout          = "2006-01-02 15:04:05"
)

var (
	// ErrRestart means the caller should start the drive again, with new settings or a new version.
	ErrRestart = errors.New("restart requested")
	// ErrNeedsUser means only the user can fix the problem, so starting again does not help.
	ErrNeedsUser = errors.New("setup problem")

	errStopRequested = errors.New("stop requested")
)

// ============================
// Types
// ============================

type Target struct {
	Name      string
	TokenFile string
	Runtime   appstate.Paths
	Config    *config.Config
}

type Options struct {
	DryRun             bool
	Force              bool
	AllowUnsafeDeletes bool
}

type connector func(ctx context.Context, target Target) (api.DriveClient, error)

type daemon struct {
	target       Target
	options      Options
	connectDrive connector
	localPath    string
	notifier     *notifier.Notifier
	updates      *updateMonitor
	reporter     *reporter
	driveService api.DriveClient
	store        *store.Store
	sharedState  *core.SharedState
}

// ============================
// Setup
// ============================

func needsUser(err error) error {
	return fmt.Errorf("%w: %w", ErrNeedsUser, err)
}

func connectGoogle(ctx context.Context, target Target) (api.DriveClient, error) {
	driveService, err := api.Connect(ctx, target.TokenFile)
	if err != nil {
		return nil, err
	}
	driveService.FollowFolder(target.Config.RemoteFolderID)
	return driveService, nil
}

func newDaemon(target Target, options Options, connect connector) *daemon {
	cooldown := time.Duration(target.Config.NotificationCooldownMs) * time.Millisecond
	desktopNotifier := notifier.New(target.Config.DesktopNotifications, cooldown)
	updates := newUpdateMonitor(target.Runtime.UpdateFile, desktopNotifier)
	initial := appstate.Status{
		PID:            os.Getpid(),
		State:          appstate.StateStarting,
		StartedAt:      time.Now(),
		WatcherHealthy: true,
		Notifications:  target.Config.DesktopNotifications,
		Version:        update.Version,
	}
	return &daemon{
		target:       target,
		options:      options,
		connectDrive: connect,
		localPath:    utils.ResolvePath(target.Config.LocalSyncPath),
		notifier:     desktopNotifier,
		updates:      updates,
		reporter:     newReporter(target.Runtime, updates.message, initial),
	}
}

// acquireLock waits a moment, because a program that only checks the lock holds it briefly.
func acquireLock(path string) (*appstate.InstanceLock, error) {
	deadline := time.Now().Add(lockWait)
	for {
		lock, err := appstate.AcquireInstanceLock(path)
		if err == nil || time.Now().After(deadline) {
			return lock, err
		}
		time.Sleep(lockRetryDelay)
	}
}

func recordEvents(path string) (stop func()) {
	journal, err := appstate.OpenEventJournal(path)
	if err != nil {
		logger.Warn("Failed to open runtime event journal", "error", err)
		return func() {}
	}
	logger.SetEventSink(func(level, category, message string, fields map[string]any) {
		_ = journal.Append(appstate.Event{Time: time.Now(), Level: level, Category: category, Message: message, Fields: fields})
	})
	return func() { logger.SetEventSink(nil) }
}

func (daemon *daemon) databasePath() string {
	return filepath.Join(daemon.localPath, daemon.target.Config.DBFileName)
}

func (daemon *daemon) prepareDatabase() error {
	if daemon.options.DryRun {
		return nil
	}
	backupPath, err := store.BackupDatabase(daemon.databasePath(), daemon.target.Config.DatabaseBackupCount)
	if err != nil {
		return daemon.critical("database-backup", "Google Drive backup failed", err)
	}
	if backupPath != "" {
		logger.Info("Database backup created", "path", backupPath)
	}
	if daemon.options.Force {
		daemon.removeSavedState()
	}
	return nil
}

func (daemon *daemon) removeSavedState() {
	logger.Info("Force flag detected. Resetting state...", "db", daemon.databasePath())
	cfg := daemon.target.Config
	for _, name := range []string{cfg.DBFileName, cfg.StateFileName, cfg.MetadataFileName} {
		if name == "" {
			continue
		}
		if err := os.Remove(filepath.Join(daemon.localPath, name)); err != nil && !os.IsNotExist(err) {
			logger.Warn("Failed to remove saved state", "file", name, "error", err)
		}
	}
}

func (daemon *daemon) connect(ctx context.Context) error {
	driveService, err := daemon.connectDrive(ctx, daemon.target)
	if err != nil {
		return needsUser(daemon.critical("authentication", "Google Drive authentication failed", err))
	}
	daemon.driveService = driveService
	return nil
}

func (daemon *daemon) openStore() error {
	dbStore, err := openStore(daemon.databasePath(), daemon.options.DryRun)
	if err != nil {
		return daemon.critical("database-open", "Google Drive sync database failed", err)
	}
	daemon.store = dbStore
	daemon.sharedState = loadSharedState(dbStore, daemon.target.Config)
	return nil
}

func (daemon *daemon) critical(key, title string, err error) error {
	logger.Error(title, "error", err)
	daemon.notifier.Critical(key, title, err.Error())
	return fmt.Errorf("%s: %w", title, err)
}

// ============================
// Syncing
// ============================

func (daemon *daemon) syncOnce(ctx context.Context, requestDryRun bool) {
	dryRun := daemon.options.DryRun || requestDryRun
	if appstate.IsPaused(daemon.target.Runtime.PauseFile) && !dryRun {
		daemon.reporter.setState(appstate.StatePaused)
		return
	}
	if daemon.updates.blocked() && !dryRun {
		logger.Warn("Sync skipped", "reason", daemon.updates.message())
		daemon.reporter.setState(appstate.StateUpdateRequired)
		return
	}
	daemon.reporter.syncStarted(dryRun)
	err := daemon.runSync(ctx, dryRun)
	if ctx.Err() != nil {
		return
	}
	daemon.reporter.syncFinished(err)
	if err != nil {
		logger.Error("Sync failed", "error", err)
		daemon.notifier.Critical("sync", "Google Drive sync failed", err.Error())
		return
	}
	daemon.notifier.Recovered("sync", "Files are syncing normally again.")
}

func (daemon *daemon) runSync(ctx context.Context, dryRun bool) error {
	token := daemon.sharedState.GetPageToken()
	options := core.SyncOptions{
		DryRun:             dryRun,
		AllowUnsafeDeletes: daemon.options.AllowUnsafeDeletes,
		OnInventory: func(localItems, remoteItems int) {
			daemon.reporter.write(func(status *appstate.Status) {
				status.LocalItems = localItems
				status.RemoteItems = remoteItems
			})
		},
		OnTasks:        daemon.reporter.planned,
		OnTaskComplete: daemon.reporter.taskFinished,
	}
	var err error
	daemon.sharedState.RunMutation(func() {
		daemon.sharedState.RunExclusive(func(remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
			err = core.Sync(ctx, daemon.driveService, remoteFiles, metadata, daemon.target.Config, &token, daemon.store, daemon.sharedState, options)
		})
	})
	if !dryRun {
		daemon.sharedState.SetPageToken(token)
	}
	return err
}

func (daemon *daemon) watchFiles(ctx context.Context) {
	isHeld := func() bool {
		return appstate.IsPaused(daemon.target.Runtime.PauseFile) || daemon.updates.blocked()
	}
	onError := func(err error) {
		daemon.reporter.write(func(status *appstate.Status) { status.WatcherHealthy = false })
		daemon.notifier.Critical("watcher", "Google Drive live sync failed", err.Error())
	}
	core.WatchLocalFiles(ctx, daemon.localPath, daemon.driveService, daemon.sharedState, daemon.target.Config, daemon.store, isHeld, onError)
}

func (daemon *daemon) keepSyncing(ctx context.Context) {
	interval := time.Duration(daemon.target.Config.PeriodicSyncIntervalMs) * time.Millisecond
	periodic := time.NewTicker(interval)
	defer periodic.Stop()
	control := time.NewTicker(controlPollInterval)
	defer control.Stop()

	daemon.announceNextSync(interval)
	for {
		select {
		case <-ctx.Done():
			return
		case <-periodic.C:
			logger.Info("Triggering periodic sync...")
			daemon.syncOnce(ctx, false)
			daemon.announceNextSync(interval)
		case <-control.C:
			daemon.answerRequests(ctx)
		}
	}
}

func (daemon *daemon) announceNextSync(interval time.Duration) {
	next := time.Now().Add(interval)
	daemon.reporter.write(func(status *appstate.Status) { status.NextSync = next })
	logger.Info("Next periodic sync scheduled", "time", next.Format(timeLayout))
}

func (daemon *daemon) answerRequests(ctx context.Context) {
	if appstate.ConsumeRequest(daemon.target.Runtime.SyncNowFile) {
		logger.Info("Manual sync requested")
		daemon.syncOnce(ctx, false)
	}
	if appstate.ConsumeRequest(daemon.target.Runtime.DryRunFile) {
		logger.Info("Dry-run preview requested")
		daemon.syncOnce(ctx, true)
	}
}

// ============================
// Stopping
// ============================

// watchStopRequests runs beside the sync, so a long sync can also be stopped.
func watchStopRequests(ctx context.Context, paths appstate.Paths, stop context.CancelCauseFunc) {
	ticker := time.NewTicker(controlPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if appstate.ConsumeRequest(paths.StopFile) {
			stop(errStopRequested)
		}
		if appstate.ConsumeRequest(paths.RestartFile) {
			stop(ErrRestart)
		}
	}
}

func dropOldStopRequests(paths appstate.Paths) {
	appstate.ConsumeRequest(paths.StopFile)
	appstate.ConsumeRequest(paths.RestartFile)
}

// close waits for a running upload before it closes the database.
func (daemon *daemon) close() {
	if daemon.store == nil {
		return
	}
	daemon.sharedState.RunMutation(func() { _ = daemon.store.Close() })
}

func (daemon *daemon) reportEnd(err error) {
	if err == nil || errors.Is(err, ErrRestart) {
		daemon.reporter.setState(appstate.StateStopped)
		return
	}
	daemon.reporter.write(func(status *appstate.Status) {
		status.State = appstate.StateError
		status.LastError = err.Error()
	})
}

// ============================
// Entry point
// ============================

// Run syncs until ctx ends or a stop is requested, which returns nil.
func Run(ctx context.Context, target Target, options Options) error {
	return runWith(ctx, target, options, connectGoogle)
}

func runWith(ctx context.Context, target Target, options Options, connect connector) error {
	if err := target.Runtime.EnsureDirectory(); err != nil {
		return err
	}
	lock, err := acquireLock(target.Runtime.LockFile)
	if err != nil {
		return needsUser(err)
	}
	defer func() { _ = lock.Close() }()
	defer recordEvents(target.Runtime.EventsFile)()

	daemon := newDaemon(target, options, connect)
	daemon.reporter.refresh()
	err = daemon.run(ctx)
	daemon.reportEnd(err)
	return err
}

func (daemon *daemon) run(parent context.Context) error {
	ctx, stop := context.WithCancelCause(parent)
	defer stop(nil)
	dropOldStopRequests(daemon.target.Runtime)
	go watchStopRequests(ctx, daemon.target.Runtime, stop)

	if !daemon.options.DryRun {
		if err := os.MkdirAll(daemon.localPath, 0755); err != nil {
			return err
		}
	}
	if err := daemon.prepareDatabase(); err != nil {
		return err
	}
	if err := daemon.connect(ctx); err != nil {
		return err
	}
	if err := daemon.openStore(); err != nil {
		return err
	}
	defer daemon.close()

	if daemon.options.DryRun {
		return daemon.runSync(ctx, true)
	}
	daemon.syncUntilStopped(ctx, stop)
	if errors.Is(context.Cause(ctx), ErrRestart) {
		return ErrRestart
	}
	return nil
}

func (daemon *daemon) syncUntilStopped(ctx context.Context, stop context.CancelCauseFunc) {
	daemon.updates.check(ctx)
	var background sync.WaitGroup
	background.Go(func() {
		daemon.updates.run(ctx, daemon.reporter.refresh, func() { stop(ErrRestart) })
	})
	daemon.syncOnce(ctx, false)
	background.Go(func() { daemon.watchFiles(ctx) })
	logger.Info("Sync started", "drive", daemon.target.Name)
	daemon.keepSyncing(ctx)
	background.Wait()
	logger.Info("Shutting down...")
}

// openStore returns no store when a dry run finds no database, so the dry run never creates one.
func openStore(path string, dryRun bool) (*store.Store, error) {
	if !dryRun {
		return store.Open(path)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}
	return store.OpenReadOnly(path)
}

func loadSharedState(dbStore *store.Store, cfg *config.Config) *core.SharedState {
	if dbStore == nil {
		return core.NewSharedState(make(types.DriveFileMap), make(map[string]*types.FileMetadata), "")
	}
	remoteFiles, err := dbStore.LoadRemoteFiles()
	if err != nil {
		logger.Warn("Failed to load remote files from database, starting fresh", "error", err)
		remoteFiles = make(types.DriveFileMap)
	} else {
		logger.Info("Loaded remote files from database.", "files", len(remoteFiles))
	}
	metadata, err := dbStore.LoadMetadata()
	if err != nil {
		logger.Warn("Failed to load metadata from database, starting fresh", "error", err)
		metadata = make(map[string]*types.FileMetadata)
	} else {
		logger.Info("Loaded metadata from database.", "entries", len(metadata))
	}
	pageToken, err := dbStore.LoadPageToken()
	if err != nil {
		logger.Warn("Failed to load page token", "error", err)
	}
	savedScope, err := dbStore.LoadScope()
	if err != nil {
		logger.Warn("Failed to load the saved sync scope", "error", err)
	}
	return core.NewStateForScope(savedScope, core.ScopeFor(cfg), remoteFiles, metadata, pageToken)
}
