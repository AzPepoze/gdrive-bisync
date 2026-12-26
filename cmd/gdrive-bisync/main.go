package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/pflag"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/daemon"
	"gdrive-bisync/internal/desktop"
	"gdrive-bisync/internal/drives"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/services/systemd"
	"gdrive-bisync/internal/supervisor"
	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const exitFailed = 1

// ============================
// Types
// ============================

type flags struct {
	setup            bool
	installService   bool
	uninstallService bool
	showLogs         bool
	status           bool
	pause            bool
	resume           bool
	tui              bool
	tray             bool
	daemon           bool
	addDrive         bool
	uninstall        bool
	drive            string
	sync             daemon.Options
	trash            trashRequest
	// count leaves out --drive and --add-drive, which alone still open a window.
	count int
}

// session is the drive that a command works on.
type session struct {
	registry  *drives.Registry
	drive     drives.Drive
	config    *config.Config
	runtime   appstate.Paths
	localPath string
}

// ============================
// Helpers
// ============================

func readFlags() flags {
	var given flags
	pflag.BoolVarP(&given.setup, "setup", "s", false, "Connect a Google account without the setup screens")
	pflag.BoolVarP(&given.sync.Force, "force", "f", false, "Force a fresh sync by deleting the database")
	pflag.BoolVar(&given.installService, "install-service", false, "Install systemd user service (Linux only)")
	pflag.BoolVar(&given.uninstallService, "uninstall-service", false, "Uninstall systemd user service (Linux only)")
	pflag.BoolVarP(&given.showLogs, "show-logs", "l", false, "Enable logging output to console")
	pflag.BoolVar(&given.sync.DryRun, "dry-run", false, "Plan and print sync actions without changing files")
	pflag.BoolVar(&given.sync.AllowUnsafeDeletes, "allow-unsafe-deletes", false, "Override configured deletion safety thresholds")
	pflag.BoolVar(&given.status, "status", false, "Show runtime status")
	pflag.BoolVar(&given.pause, "pause", false, "Pause periodic sync and watcher uploads")
	pflag.BoolVar(&given.resume, "resume", false, "Resume syncing")
	pflag.BoolVar(&given.trash.list, "trash-list", false, "List recoverable trash entries (local and Google Drive)")
	pflag.StringSliceVar(&given.trash.ids, "trash-restore", nil, "Restore trash entries by ID, comma separated (e.g. ID1,ID2)")
	pflag.StringVar(&given.trash.pattern, "trash-restore-path", "", "Restore every trash entry whose path or parent folder matches a pattern, e.g. 'Work/career *'")
	pflag.BoolVar(&given.tui, "tui", false, "Open the terminal management interface")
	pflag.StringVar(&given.drive, "drive", "", "Name of the drive to use (default: the first one)")
	pflag.BoolVar(&given.daemon, "daemon", false, "Sync one drive in this process")
	pflag.BoolVar(&given.tray, "tray", false, "Sync every drive and show the tray icon (Windows only)")
	pflag.BoolVar(&given.addDrive, "add-drive", false, "Open the setup screens to add a drive")
	pflag.BoolVar(&given.uninstall, "uninstall", false, "Remove the installed program and keep all synced files (Windows only)")
	pflag.Parse()
	given.count = pflag.NFlag()
	if given.drive != "" {
		given.count--
	}
	if given.addDrive {
		given.count--
	}
	return given
}

func stdoutIsTerminal() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func shouldOpenTUI(explicitFlagCount int, terminal bool) bool {
	return explicitFlagCount == 0 && terminal
}

func openedFromDesktop(given flags) bool {
	return desktop.Supported && given.count == 0 && (!desktop.HasConsole() || desktop.OwnsConsole())
}

func fail(message string, err error) int {
	logger.Error(message, "error", err)
	return exitFailed
}

// ============================
// Drive commands
// ============================

func openSession(registry *drives.Registry, name string) (session, error) {
	drive, err := registry.Find(name)
	if err != nil {
		return session{}, err
	}
	paths := registry.DrivePaths(drive.ID)
	cfg, err := config.Load(paths.ConfigFile)
	if err != nil {
		return session{}, err
	}
	if cfg.LocalSyncPath == "" || cfg.RemoteFolderID == "" {
		return session{}, fmt.Errorf("LOCAL_SYNC_PATH and REMOTE_FOLDER_ID must be configured")
	}
	if err := paths.Runtime.EnsureDirectory(); err != nil {
		return session{}, err
	}
	return session{
		registry:  registry,
		drive:     drive,
		config:    cfg,
		runtime:   paths.Runtime,
		localPath: utils.ResolvePath(cfg.LocalSyncPath),
	}, nil
}

func (session session) tokenFile() string {
	return session.registry.AccountPaths(session.drive.AccountID).TokenFile
}

func (session session) printStatus() int {
	status, err := appstate.ReadStatus(session.runtime.StatusFile)
	if err != nil {
		fmt.Println("gdrive-bisync is stopped or status is unavailable")
		return 0
	}
	paused := appstate.IsPaused(session.runtime.PauseFile)
	fmt.Printf("state=%s pid=%d paused=%v tasks=%d last_sync=%s error=%q\n", status.State, status.PID, paused, status.TaskCount, status.LastSyncFinished.Format("2006-01-02T15:04:05Z07:00"), status.LastError)
	if status.UpdateMessage != "" {
		fmt.Println(status.UpdateMessage)
	}
	return 0
}

func (session session) setPaused(paused bool) int {
	if err := appstate.SetPaused(session.runtime.PauseFile, paused); err != nil {
		return fail("Failed to update pause state", err)
	}
	fmt.Printf("sync paused=%v\n", paused)
	return 0
}

func (session session) sync(options daemon.Options) int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	target := daemon.Target{
		Name:      session.drive.Name,
		TokenFile: session.tokenFile(),
		Runtime:   session.runtime,
		Config:    session.config,
	}
	return exitCode(daemon.Run(ctx, target, options))
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return supervisor.ExitStopped
	case errors.Is(err, daemon.ErrRestart):
		return supervisor.ExitRestart
	case errors.Is(err, daemon.ErrNeedsUser):
		logger.Error("Sync stopped", "error", err)
		return supervisor.ExitNeedsUser
	default:
		return fail("Sync stopped", err)
	}
}

func runDriveCommand(registry *drives.Registry, given flags) int {
	current, err := openSession(registry, given.drive)
	if err != nil {
		logger.Error("Failed to open the drive", "error", err)
		logger.Info("Open gdrive-bisync without options to set it up.")
		return supervisor.ExitNeedsUser
	}
	logger.Init(given.showLogs || current.config.ShowLogs || given.sync.DryRun)
	switch {
	case given.status:
		return current.printStatus()
	case given.pause || given.resume:
		return current.setPaused(given.pause)
	case given.trash.isTrashCommand():
		return runTrashCommand(current, given.trash)
	default:
		return current.sync(given.sync)
	}
}

// ============================
// Entry point
// ============================

func run(given flags) int {
	logger.Init(given.showLogs)
	defer logger.Close()

	locations, err := drives.DefaultLocations()
	if err != nil {
		return fail("Failed to find the settings folder", err)
	}
	if given.installService || given.uninstallService {
		return runServiceCommand(given.installService)
	}
	if openedFromDesktop(given) {
		return openFromDesktop(locations, given)
	}
	if given.uninstall {
		return runUninstall(locations)
	}
	if given.tray {
		return runTray(locations)
	}
	registry, err := drives.Load(locations)
	if err != nil {
		logger.Error("Failed to read the list of drives", "error", err)
		return supervisor.ExitNeedsUser
	}
	if given.setup {
		return runSetup(registry)
	}
	if given.tui || shouldOpenTUI(given.count, stdoutIsTerminal()) {
		return runDashboard(locations, given)
	}
	return runDriveCommand(registry, given)
}

func runServiceCommand(install bool) int {
	logger.Init(true)
	action := systemd.UninstallService
	if install {
		action = systemd.InstallService
	}
	if err := action(); err != nil {
		return fail("Failed to change the service", err)
	}
	return 0
}

func main() {
	os.Exit(run(readFlags()))
}
