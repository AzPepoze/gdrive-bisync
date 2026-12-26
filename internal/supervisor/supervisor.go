// Package supervisor keeps one sync process running for each drive.
package supervisor

import (
	"context"
	"errors"
	"sync"
	"time"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
)

// ============================
// Config
// ============================

const (
	checkInterval = time.Second
	restartDelay  = 10 * time.Second
	stopTimeout   = 30 * time.Second
	stopPoll      = 100 * time.Millisecond
	holdAttempts  = 5
)

var ErrStillRunning = errors.New("the drive did not stop syncing in time. Try again in a moment")

// Exit codes that a sync process ends with.
const (
	ExitStopped   = 0
	ExitNeedsUser = 2
	ExitRestart   = 75
)

// ============================
// Types
// ============================

// Process is a running sync process.
type Process interface {
	Wait() (exitCode int)
	Kill() error
}

type Launcher func(driveID string) (Process, error)

type DriveStatus struct {
	Drive  drives.Drive
	Status appstate.Status
}

type worker struct {
	drive     drives.Drive
	paths     appstate.Paths
	process   Process
	ended     chan int
	nextStart time.Time
	needsUser bool
}

type Supervisor struct {
	locations drives.Locations
	launch    Launcher
	now       func() time.Time

	mu      sync.Mutex
	workers []*worker
}

func New(locations drives.Locations, launch Launcher) *Supervisor {
	return &Supervisor{locations: locations, launch: launch, now: time.Now}
}

// ============================
// One drive
// ============================

func (worker *worker) running() bool {
	return worker.process != nil
}

func (worker *worker) start(launch Launcher, now time.Time) {
	process, err := launch(worker.drive.ID)
	if err != nil {
		logger.Error("Failed to start syncing", "drive", worker.drive.Name, "error", err)
		worker.nextStart = now.Add(restartDelay)
		return
	}
	worker.process = process
	worker.ended = make(chan int, 1)
	go func(ended chan<- int) { ended <- process.Wait() }(worker.ended)
}

func (worker *worker) collectExit(now time.Time) {
	if !worker.running() {
		return
	}
	select {
	case code := <-worker.ended:
		worker.process = nil
		worker.needsUser = code == ExitNeedsUser
		worker.nextStart = now
		if code != ExitRestart && code != ExitStopped {
			worker.nextStart = now.Add(restartDelay)
			logger.Warn("Sync process ended", "drive", worker.drive.Name, "code", code)
		}
	default:
	}
}

// wantsStart leaves a drive with a setup problem alone until the user changed something or asks for a sync.
func (worker *worker) wantsStart(now time.Time) bool {
	if worker.running() {
		return false
	}
	if worker.needsUser {
		changed := appstate.ConsumeRequest(worker.paths.RestartFile) || appstate.ConsumeRequest(worker.paths.SyncNowFile)
		worker.needsUser = !changed
		return changed
	}
	return !now.Before(worker.nextStart)
}

func (worker *worker) stop() {
	if !worker.running() {
		return
	}
	if err := appstate.Request(worker.paths.StopFile); err != nil {
		logger.Warn("Failed to ask a sync process to stop", "drive", worker.drive.Name, "error", err)
	}
	select {
	case <-worker.ended:
	case <-time.After(stopTimeout):
		logger.Warn("A sync process did not stop in time", "drive", worker.drive.Name)
		_ = worker.process.Kill()
	}
	worker.process = nil
}

// stateWithoutProcess is "starting" while a restart is due, so changing settings does not look like a problem.
func (worker *worker) stateWithoutProcess() string {
	if worker.needsUser {
		return appstate.StateStopped
	}
	return appstate.StateStarting
}

func (worker *worker) status() DriveStatus {
	status, err := appstate.ReadStatus(worker.paths.StatusFile)
	if err != nil {
		status = appstate.Status{State: appstate.StateStarting}
	}
	status.Paused = appstate.IsPaused(worker.paths.PauseFile)
	if !worker.running() && status.State != appstate.StateError {
		status.State = worker.stateWithoutProcess()
	}
	return DriveStatus{Drive: worker.drive, Status: status}
}

// ============================
// All drives
// ============================

func (supervisor *Supervisor) Statuses() []DriveStatus {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	statuses := make([]DriveStatus, 0, len(supervisor.workers))
	for _, worker := range supervisor.workers {
		statuses = append(statuses, worker.status())
	}
	return statuses
}

// Run follows the list of drives until ctx ends, then stops every sync process.
func (supervisor *Supervisor) Run(ctx context.Context) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		supervisor.check()
		select {
		case <-ctx.Done():
			supervisor.follow(nil)
			return
		case <-ticker.C:
		}
	}
}

func (supervisor *Supervisor) check() {
	registry, err := drives.Load(supervisor.locations)
	if err != nil {
		logger.Error("Failed to read the list of drives", "error", err)
		return
	}
	supervisor.follow(registry.Drives)

	now := supervisor.now()
	for _, worker := range supervisor.current() {
		if supervisor.shouldStart(worker, now) && StopRunning(worker.paths) {
			supervisor.start(worker, now)
		}
	}
}

func (supervisor *Supervisor) shouldStart(worker *worker, now time.Time) bool {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	worker.collectExit(now)
	return worker.wantsStart(now)
}

func (supervisor *Supervisor) start(worker *worker, now time.Time) {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	worker.start(supervisor.launch, now)
}

func (supervisor *Supervisor) current() []*worker {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	return append([]*worker(nil), supervisor.workers...)
}

// follow adds workers for new drives and stops the workers of removed drives.
func (supervisor *Supervisor) follow(wanted []drives.Drive) {
	known := make(map[string]*worker)
	for _, worker := range supervisor.current() {
		known[worker.drive.ID] = worker
	}
	next := make([]*worker, 0, len(wanted))
	for _, drive := range wanted {
		existing := known[drive.ID]
		delete(known, drive.ID)
		if existing == nil {
			paths := supervisor.locations.Drive(drive.ID).Runtime
			existing = &worker{drive: drive, paths: paths}
		}
		next = append(next, existing)
	}
	supervisor.mu.Lock()
	for index, drive := range wanted {
		next[index].drive = drive
	}
	supervisor.workers = next
	supervisor.mu.Unlock()
	stopAll(known)
}

func stopAll(workers map[string]*worker) {
	var stopping sync.WaitGroup
	for _, worker := range workers {
		stopping.Go(worker.stop)
	}
	stopping.Wait()
}

// ============================
// Leftover processes
// ============================

// WhileStopped runs work while no process syncs this drive. Holding the lock keeps a new process from starting.
func WhileStopped(paths appstate.Paths, work func() error) error {
	if err := paths.EnsureDirectory(); err != nil {
		return err
	}
	for range holdAttempts {
		if !StopRunning(paths) {
			break
		}
		lock, err := appstate.AcquireInstanceLock(paths.LockFile)
		if err != nil {
			continue // The tray started the drive again in between.
		}
		defer func() { _ = lock.Close() }()
		return work()
	}
	return ErrStillRunning
}

// StopRunning asks a process that already syncs this drive to stop, for example one left over
// from an older version, and waits until it did.
func StopRunning(paths appstate.Paths) bool {
	if !appstate.IsLocked(paths.LockFile) {
		return true
	}
	if err := appstate.Request(paths.StopFile); err != nil {
		return false
	}
	deadline := time.Now().Add(stopTimeout)
	for time.Now().Before(deadline) {
		if !appstate.IsLocked(paths.LockFile) {
			return true
		}
		time.Sleep(stopPoll)
	}
	return false
}
