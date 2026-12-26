package supervisor

import (
	"context"
	"sync"
	"testing"
	"time"

	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/drives"
)

type fakeProcess struct {
	exit chan int
}

func (process *fakeProcess) Wait() int   { return <-process.exit }
func (process *fakeProcess) Kill() error { return nil }

type fakeLauncher struct {
	mu        sync.Mutex
	processes map[string][]*fakeProcess
}

func (launcher *fakeLauncher) launch(driveID string) (Process, error) {
	launcher.mu.Lock()
	defer launcher.mu.Unlock()
	process := &fakeProcess{exit: make(chan int, 1)}
	launcher.processes[driveID] = append(launcher.processes[driveID], process)
	return process, nil
}

func (launcher *fakeLauncher) started(driveID string) int {
	launcher.mu.Lock()
	defer launcher.mu.Unlock()
	return len(launcher.processes[driveID])
}

type bench struct {
	t          *testing.T
	locations  drives.Locations
	registry   *drives.Registry
	launcher   *fakeLauncher
	supervisor *Supervisor
	clock      time.Time
}

func newBench(t *testing.T, names ...string) *bench {
	folder := t.TempDir()
	locations := drives.Locations{Settings: folder, Main: folder + "/config", State: folder + "/state"}
	registry, err := drives.Load(locations)
	if err != nil {
		t.Fatal(err)
	}
	launcher := &fakeLauncher{processes: map[string][]*fakeProcess{}}
	b := &bench{t: t, locations: locations, registry: registry, launcher: launcher, supervisor: New(locations, launcher.launch), clock: time.Now()}
	b.supervisor.now = func() time.Time { return b.clock }
	for _, name := range names {
		b.add(name)
	}
	return b
}

func (b *bench) add(name string) drives.Drive {
	b.t.Helper()
	drive, err := b.registry.AddDrive(drives.NewDrive{Name: name, AccountID: "main", RemoteFolderID: "id", LocalPath: b.t.TempDir()})
	if err != nil {
		b.t.Fatal(err)
	}
	if err := b.registry.DrivePaths(drive.ID).Runtime.EnsureDirectory(); err != nil {
		b.t.Fatal(err)
	}
	return drive
}

// end finishes the latest process of a drive and waits until the supervisor saw it.
func (b *bench) end(driveID string, code int) {
	b.t.Helper()
	processes := b.launcher.processes[driveID]
	processes[len(processes)-1].exit <- code
	time.Sleep(20 * time.Millisecond)
	b.supervisor.check()
}

func (b *bench) assertStarted(driveID string, want int) {
	b.t.Helper()
	if got := b.launcher.started(driveID); got != want {
		b.t.Fatalf("drive %s was started %d times, want %d", driveID, got, want)
	}
}

func TestOneCrashLeavesOtherDrivesRunning(t *testing.T) {
	b := newBench(t, "Work", "Home")
	first, second := b.registry.Drives[0].ID, b.registry.Drives[1].ID
	b.supervisor.check()
	b.end(first, 1)
	b.assertStarted(first, 1)
	b.assertStarted(second, 1)

	b.clock = b.clock.Add(restartDelay)
	b.supervisor.check()
	b.assertStarted(first, 2)
	b.assertStarted(second, 1)
}

func TestRestartCodeStartsAgainAtOnce(t *testing.T) {
	b := newBench(t, "Work")
	id := b.registry.Drives[0].ID
	b.supervisor.check()
	b.end(id, ExitRestart)
	b.assertStarted(id, 2)
}

func TestSetupProblemWaitsForTheUser(t *testing.T) {
	b := newBench(t, "Work")
	id := b.registry.Drives[0].ID
	b.supervisor.check()
	b.end(id, ExitNeedsUser)
	b.clock = b.clock.Add(time.Hour)
	b.supervisor.check()
	b.assertStarted(id, 1)

	if err := appstate.Request(b.registry.DrivePaths(id).Runtime.RestartFile); err != nil {
		t.Fatal(err)
	}
	b.supervisor.check()
	b.assertStarted(id, 2)
}

func TestRemovedDriveIsAskedToStopAndNewDriveStarts(t *testing.T) {
	b := newBench(t, "Work")
	removed := b.registry.Drives[0]
	b.supervisor.check()
	paths := b.registry.DrivePaths(removed.ID).Runtime
	added := b.add("Home")
	if err := b.registry.RemoveDrive(removed.ID); err != nil {
		t.Fatal(err)
	}
	go func() {
		for !appstate.ConsumeRequest(paths.StopFile) {
			time.Sleep(time.Millisecond)
		}
		b.launcher.processes[removed.ID][0].exit <- ExitStopped
	}()
	b.supervisor.check()
	b.assertStarted(added.ID, 1)
	if statuses := b.supervisor.Statuses(); len(statuses) != 1 || statuses[0].Drive.ID != added.ID {
		t.Fatalf("unexpected drives: %+v", statuses)
	}
}

func TestRunStopsEveryDriveWhenItEnds(t *testing.T) {
	b := newBench(t, "Work", "Home")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		b.supervisor.Run(ctx)
		close(done)
	}()
	for _, drive := range b.registry.Drives {
		for b.launcher.started(drive.ID) == 0 {
			time.Sleep(time.Millisecond)
		}
		paths := b.registry.DrivePaths(drive.ID).Runtime
		process := b.launcher.processes[drive.ID][0]
		go func() {
			for !appstate.ConsumeRequest(paths.StopFile) {
				time.Sleep(time.Millisecond)
			}
			process.exit <- ExitStopped
		}()
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("supervisor did not stop")
	}
}
