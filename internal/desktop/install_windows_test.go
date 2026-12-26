//go:build windows

package desktop

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// testInstallation builds an installation in temp folders. The folder name has a space and Thai letters.
func testInstallation(t *testing.T) Installation {
	t.Helper()
	root := testRegistryRoot(t)
	return Installation{
		Folder:       filepath.Join(t.TempDir(), "my folder ทดสอบ"),
		StartMenu:    filepath.Join(t.TempDir(), "Start Menu"),
		RunKey:       root + `\Run`,
		UninstallKey: root + `\Uninstall`,
	}
}

func writeSource(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "source.exe")
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func readFile(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readShortcutTarget(t *testing.T, path string) string {
	t.Helper()
	const rawPath = 4
	var target [windows.MAX_PATH]uint16
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	err = withShortcut(func(shortcut shortcut) error {
		if err := callMethod(shortcut.fileMethods().load, uintptr(unsafe.Pointer(shortcut.file)), uintptr(unsafe.Pointer(pointer)), 0); err != nil {
			return err
		}
		return callMethod(shortcut.linkMethods().getPath, uintptr(unsafe.Pointer(shortcut.link)), uintptr(unsafe.Pointer(&target[0])), uintptr(len(target)), 0, rawPath)
	})
	if err != nil {
		t.Fatal(err)
	}
	return windows.UTF16ToString(target[:])
}

func TestInstallCopiesProgramAndWritesEntries(t *testing.T) {
	installation := testInstallation(t)
	if err := installation.Install(writeSource(t, "first build"), "1.2.3"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, installation.Program()); got != "first build" {
		t.Fatalf("installed program = %q; want %q", got, "first build")
	}
	shortcut := installation.shortcutPath()
	if got := readShortcutTarget(t, shortcut); got != installation.Program() {
		t.Fatalf("shortcut target = %q; want %q", got, installation.Program())
	}
	if got := installation.Version(); got != "1.2.3" {
		t.Fatalf("Version() = %q; want %q", got, "1.2.3")
	}
	if !installation.Holds(installation.Program()) {
		t.Fatal("Holds(installed program) = false; want true")
	}
}

func TestInstallReplacesExistingFile(t *testing.T) {
	installation := testInstallation(t)
	if err := installation.Install(writeSource(t, "old build"), "1"); err != nil {
		t.Fatal(err)
	}
	if err := installation.Install(writeSource(t, "new build"), "2"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, installation.Program()); got != "new build" {
		t.Fatalf("installed program = %q; want %q", got, "new build")
	}
	leftovers, err := filesMatching(installation.Folder, oldPrograms)
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("old programs left behind = %v, %v; want none", leftovers, err)
	}
}

func TestInstallWhileOldProgramRuns(t *testing.T) {
	installation := testInstallation(t)
	pingSource := filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe")
	if err := installation.Install(pingSource, "1"); err != nil {
		t.Fatal(err)
	}
	running := exec.Command(installation.Program(), "-n", "30", "127.0.0.1")
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = running.Process.Kill()
		_ = running.Wait()
	}()
	if err := installation.Install(writeSource(t, "replacement"), "2"); err != nil {
		t.Fatalf("Install while the old program runs: %v", err)
	}
	if got := readFile(t, installation.Program()); got != "replacement" {
		t.Fatalf("installed program = %q; want %q", got, "replacement")
	}
}

func TestUninstallRemovesRunningProgramLater(t *testing.T) {
	const cleanupLimit = 15 * time.Second
	installation := testInstallation(t)
	pingSource := filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe")
	if err := installation.Install(pingSource, "1"); err != nil {
		t.Fatal(err)
	}
	running := exec.Command(installation.Program(), "-n", "30", "127.0.0.1")
	running.Dir = installation.Folder
	if err := running.Start(); err != nil {
		t.Fatal(err)
	}
	if err := installation.Uninstall(); err != nil {
		t.Error(err)
	}
	_ = running.Process.Kill()
	_ = running.Wait()
	for deadline := time.Now().Add(cleanupLimit); isFolder(installation.Folder); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the install folder is still there after the cleanup")
		}
	}
}

func TestAutostartTwiceEachWay(t *testing.T) {
	installation := testInstallation(t)
	for _, enabled := range []bool{true, true, false, false} {
		if err := installation.SetAutostart(enabled); err != nil {
			t.Fatalf("SetAutostart(%v) = %v; want nil", enabled, err)
		}
		got, err := installation.Autostart()
		if err != nil || got != enabled {
			t.Fatalf("Autostart() = %v, %v; want %v", got, err, enabled)
		}
	}
}

func TestAutostartValueStartsTray(t *testing.T) {
	installation := testInstallation(t)
	if err := installation.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	got, err := readStringValue(installation.RunKey, AppName)
	want := quoted(installation.Program()) + " " + TrayFlag
	if err != nil || got != want {
		t.Fatalf("autostart value = %q, %v; want %q", got, err, want)
	}
}

func TestUninstallRemovesOurs(t *testing.T) {
	installation := testInstallation(t)
	if err := installation.Install(writeSource(t, "build"), "1"); err != nil {
		t.Fatal(err)
	}
	if err := installation.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(installation.Folder, "notes.txt")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installation.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(installation.shortcutPath()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("shortcut after uninstall: %v; want not exist", err)
	}
	if _, err := os.Stat(installation.Program()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("program after uninstall: %v; want not exist", err)
	}
	if autostart, err := installation.Autostart(); err != nil || autostart {
		t.Fatalf("Autostart() after uninstall = %v, %v; want false", autostart, err)
	}
	if _, err := readStringValue(installation.UninstallKey, "DisplayVersion"); !isMissing(err) {
		t.Fatalf("uninstall entry after uninstall: %v; want missing", err)
	}
	if got := readFile(t, unrelated); got != "keep" {
		t.Fatalf("unrelated file = %q; want %q", got, "keep")
	}
}

func TestOpenRefusesFilesAndPlainLinks(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "tool.exe")
	if err := os.WriteFile(exe, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{exe, "http://localhost/test"} {
		if err := Open(target); err == nil {
			t.Fatalf("Open(%q) = nil; want an error", target)
		}
	}
}
