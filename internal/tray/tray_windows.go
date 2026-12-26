package tray

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/systray"

	"gdrive-bisync/internal/supervisor"
)

// ============================
// Config
// ============================

const refreshInterval = time.Second

const (
	titleOpenDashboard    = "Open dashboard"
	titleSyncNow          = "Sync now"
	titlePause            = "Pause"
	titleResume           = "Resume"
	titleOpenFolder       = "Open folder"
	titleStartWithWindows = "Start with Windows"
	titleUpdate           = "Update available…"
	titleQuit             = "Quit"
	titleAddDrive         = "Add another drive…"
	titleSetUpDrive       = "Set up a drive…"
)

// ============================
// Types
// ============================

type tray struct {
	ctx           context.Context
	cancel        context.CancelFunc
	actions       Actions
	ready         chan struct{}
	workers       sync.WaitGroup
	dashboardBusy atomic.Bool
	build         *menuBuild
	shownMood     mood
	shownTip      string
}

// menuBuild is one menu, from its first item to the reset that replaces it.
type menuBuild struct {
	ctx         context.Context
	cancel      context.CancelFunc
	driveIDs    []string
	rows        []*driveRow
	autostart   *systray.MenuItem
	update      *systray.MenuItem
	updateShown bool
}

type driveRow struct {
	submenu    *systray.MenuItem
	pause      *systray.MenuItem
	title      string
	pauseLabel string
}

// ============================
// Menu
// ============================

func (t *tray) rebuild(statuses []supervisor.DriveStatus) {
	if t.build != nil {
		t.build.cancel()
		systray.ResetMenu()
	}
	t.build = t.newMenu(statuses)
}

func (t *tray) newMenu(statuses []supervisor.DriveStatus) *menuBuild {
	ctx, cancel := context.WithCancel(t.ctx)
	build := &menuBuild{ctx: ctx, cancel: cancel, driveIDs: driveIDsOf(statuses)}
	t.watch(build, systray.AddMenuItem(titleOpenDashboard, ""), t.openDashboard)
	systray.AddSeparator()
	for _, drive := range statuses {
		build.rows = append(build.rows, t.addDriveRow(build, drive))
	}
	t.watch(build, systray.AddMenuItem(addDriveTitle(len(statuses)), ""), t.actions.AddDrive)
	systray.AddSeparator()
	build.autostart = systray.AddMenuItemCheckbox(titleStartWithWindows, "", false)
	t.watch(build, build.autostart, t.toggleAutostart)
	build.update = systray.AddMenuItem(titleUpdate, "")
	build.update.Hide()
	t.watch(build, build.update, t.actions.OpenUpdatePage)
	t.watch(build, systray.AddMenuItem(titleQuit, ""), t.cancel)
	return build
}

func (t *tray) addDriveRow(build *menuBuild, drive supervisor.DriveStatus) *driveRow {
	id := drive.Drive.ID
	submenu := systray.AddMenuItem("", "")
	syncNow := submenu.AddSubMenuItem(titleSyncNow, "")
	pause := submenu.AddSubMenuItem("", "")
	openFolder := submenu.AddSubMenuItem(titleOpenFolder, "")
	openDashboard := submenu.AddSubMenuItem(titleOpenDashboard, "")
	t.watch(build, syncNow, func() { t.actions.SyncNow(id) })
	t.watch(build, pause, func() { t.togglePause(id) })
	t.watch(build, openFolder, func() { t.actions.OpenFolder(id) })
	t.watch(build, openDashboard, func() { t.actions.OpenDashboard(id) })
	row := &driveRow{submenu: submenu, pause: pause}
	row.show(drive)
	return row
}

// watch runs run for every click on item, until the build ends or the item is removed.
func (t *tray) watch(build *menuBuild, item *systray.MenuItem, run func()) {
	var busy atomic.Bool
	t.workers.Add(1)
	go func() {
		defer t.workers.Done()
		for {
			select {
			case <-build.ctx.Done():
				return
			case _, ok := <-item.ClickedCh:
				if !ok {
					return
				}
				t.runOnce(&busy, run)
			}
		}
	}()
}

// runOnce starts run in its own goroutine, unless the same item is already running it.
func (t *tray) runOnce(busy *atomic.Bool, run func()) {
	if !busy.CompareAndSwap(false, true) {
		return
	}
	t.workers.Add(1)
	go func() {
		defer t.workers.Done()
		defer busy.Store(false)
		run()
	}()
}

func (t *tray) openDashboard() {
	t.actions.OpenDashboard("")
}

func (t *tray) toggleAutostart() {
	t.actions.SetAutostart(!t.actions.Autostart())
}

func (t *tray) togglePause(driveID string) {
	t.actions.SetPaused(driveID, !t.pausedNow(driveID))
}

func (t *tray) pausedNow(driveID string) bool {
	for _, drive := range t.actions.Statuses() {
		if drive.Drive.ID == driveID {
			return drive.Status.Paused
		}
	}
	return false
}

// ============================
// Refresh
// ============================

func (t *tray) refresh() {
	statuses := t.actions.Statuses()
	if t.build == nil || !sameDrives(t.build.driveIDs, statuses) {
		t.rebuild(statuses)
	}
	t.showMood(worstMood(statuses))
	t.showTooltip(tooltip(statuses))
	t.build.showRows(statuses)
	t.build.showUpdate(updateMessage(statuses))
	t.build.showAutostart(t.actions.Autostart())
}

func (t *tray) showMood(next mood) {
	if next == t.shownMood {
		return
	}
	systray.SetIcon(iconFor(next))
	t.shownMood = next
}

func (t *tray) showTooltip(next string) {
	if next == t.shownTip {
		return
	}
	systray.SetTooltip(next)
	t.shownTip = next
}

func (build *menuBuild) showRows(statuses []supervisor.DriveStatus) {
	for index, drive := range statuses {
		build.rows[index].show(drive)
	}
}

func (row *driveRow) show(drive supervisor.DriveStatus) {
	if title := driveTitle(drive); title != row.title {
		row.submenu.SetTitle(title)
		row.title = title
	}
	if label := pauseLabel(drive.Status.Paused); label != row.pauseLabel {
		row.pause.SetTitle(label)
		row.pauseLabel = label
	}
}

func (build *menuBuild) showUpdate(message string) {
	want := message != ""
	if want == build.updateShown {
		return
	}
	if want {
		build.update.Show()
	} else {
		build.update.Hide()
	}
	build.updateShown = want
}

func (build *menuBuild) showAutostart(enabled bool) {
	if build.autostart.Checked() == enabled {
		return
	}
	if enabled {
		build.autostart.Check()
	} else {
		build.autostart.Uncheck()
	}
}

func (t *tray) refreshLoop() {
	defer t.workers.Done()
	select {
	case <-t.ready:
	case <-t.ctx.Done():
		return
	}
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		t.refresh()
		select {
		case <-t.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ============================
// Helpers
// ============================

func (t *tray) onReady() {
	systray.SetIcon(iconFor(moodIdle))
	systray.SetOnTapped(func() { t.runOnce(&t.dashboardBusy, t.openDashboard) })
	close(t.ready)
}

// quitOnCancel quits the tray loop when the context ends; loopDone means the loop already ended.
func (t *tray) quitOnCancel(loopDone <-chan struct{}) {
	defer t.workers.Done()
	select {
	case <-t.ctx.Done():
		systray.Quit()
	case <-loopDone:
	}
}

func sameDrives(driveIDs []string, statuses []supervisor.DriveStatus) bool {
	if len(driveIDs) != len(statuses) {
		return false
	}
	for index, drive := range statuses {
		if driveIDs[index] != drive.Drive.ID {
			return false
		}
	}
	return true
}

func driveIDsOf(statuses []supervisor.DriveStatus) []string {
	ids := make([]string, 0, len(statuses))
	for _, drive := range statuses {
		ids = append(ids, drive.Drive.ID)
	}
	return ids
}

func pauseLabel(paused bool) string {
	if paused {
		return titleResume
	}
	return titlePause
}

func addDriveTitle(driveCount int) string {
	if driveCount == 0 {
		return titleSetUpDrive
	}
	return titleAddDrive
}

// ============================
// Entry point
// ============================

// Run shows the icon until the user chooses Quit or ctx ends.
func Run(parent context.Context, actions Actions) error {
	runtime.LockOSThread()
	ctx, cancel := context.WithCancel(parent)
	t := &tray{
		ctx:       ctx,
		cancel:    cancel,
		actions:   actions,
		ready:     make(chan struct{}),
		shownMood: moodIdle,
	}
	loopDone := make(chan struct{})
	t.workers.Add(2)
	go t.refreshLoop()
	go t.quitOnCancel(loopDone)
	systray.Run(t.onReady, nil)
	close(loopDone)
	cancel()
	t.workers.Wait()
	return nil
}
