//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// ============================
// Config
// ============================

const (
	publisher     = "AzPepoze"
	uninstallFlag = "--uninstall"
	runKeyPath    = `Software\Microsoft\Windows\CurrentVersion\Run`
	uninstallRoot = `Software\Microsoft\Windows\CurrentVersion\Uninstall\`
	programFiles  = AppName + "*.exe"
	oldPrograms   = AppName + ".old*.exe"
	tempPattern   = ".install-*.tmp"
	cleanupWait   = "ping -n 4 127.0.0.1 >nul"
)

// ============================
// Types
// ============================

type stringValue struct {
	name, data string
}

// ============================
// Helpers
// ============================

func quoted(file string) string {
	return `"` + file + `"`
}

func (installation Installation) shortcutPath() string {
	return filepath.Join(installation.StartMenu, shortcutName)
}

func (installation Installation) oldProgramPath() string {
	return filepath.Join(installation.Folder, AppName+".old.exe")
}

// filesMatching lists the files in folder whose names match pattern. A missing folder has none.
func filesMatching(folder, pattern string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var matches []string
	for _, entry := range entries {
		matched, err := path.Match(pattern, entry.Name())
		if err != nil {
			return nil, err
		}
		if matched && !entry.IsDir() {
			matches = append(matches, filepath.Join(folder, entry.Name()))
		}
	}
	return matches, nil
}

func copyToTemp(source, folder string) (string, error) {
	input, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer input.Close()
	output, err := os.CreateTemp(folder, tempPattern)
	if err != nil {
		return "", err
	}
	if err := copyAndSync(output, input); err != nil {
		_ = output.Close()
		_ = os.Remove(output.Name())
		return "", err
	}
	return output.Name(), nil
}

func copyAndSync(output *os.File, input io.Reader) error {
	if _, err := io.Copy(output, input); err != nil {
		return err
	}
	if err := output.Sync(); err != nil {
		return err
	}
	return output.Close()
}

// moveAside renames the installed program so a new file can take its place. It returns "" when nothing was installed.
func (installation Installation) moveAside() (string, error) {
	program := installation.Program()
	if _, err := os.Stat(program); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	target := installation.oldProgramPath()
	if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		target = filepath.Join(installation.Folder, fmt.Sprintf("%s.old-%d.exe", AppName, time.Now().UnixNano()))
	}
	if err := os.Rename(program, target); err != nil {
		return "", err
	}
	return target, nil
}

// replaceProgram puts the new file in place. A running program can be renamed but not overwritten, so the old one moves aside first.
func (installation Installation) replaceProgram(temp string) error {
	program := installation.Program()
	moved, err := installation.moveAside()
	if err != nil {
		return err
	}
	if err := os.Rename(temp, program); err != nil {
		if moved == "" {
			return err
		}
		return errors.Join(err, os.Rename(moved, program))
	}
	return nil
}

// removeOldPrograms deletes leftovers from earlier installs. Files that still run stay until the next install.
func (installation Installation) removeOldPrograms() {
	files, _ := filesMatching(installation.Folder, oldPrograms)
	for _, file := range files {
		_ = os.Remove(file)
	}
}

func (installation Installation) writeShortcut() error {
	if err := os.MkdirAll(installation.StartMenu, 0o755); err != nil {
		return err
	}
	return saveShortcut(installation.shortcutPath(), installation.Program(), installation.Folder, shortcutDescription)
}

func (installation Installation) writeUninstallEntry(version string) error {
	key, err := createKey(installation.UninstallKey)
	if err != nil {
		return err
	}
	defer key.Close()
	for _, value := range installation.uninstallStrings(version) {
		if err := key.SetStringValue(value.name, value.data); err != nil {
			return err
		}
	}
	for _, name := range []string{"NoModify", "NoRepair"} {
		if err := key.SetDWordValue(name, 1); err != nil {
			return err
		}
	}
	return nil
}

func (installation Installation) uninstallStrings(version string) []stringValue {
	return []stringValue{
		{"DisplayName", AppName},
		{"DisplayVersion", version},
		{"Publisher", publisher},
		{"DisplayIcon", installation.Program()},
		{"InstallLocation", installation.Folder},
		{"UninstallString", quoted(installation.Program()) + " " + uninstallFlag},
	}
}

func (installation Installation) removeProgramFiles() error {
	files, err := filesMatching(installation.Folder, programFiles)
	if err != nil {
		return err
	}
	var locked []string
	for _, file := range files {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			locked = append(locked, file)
		}
	}
	if len(locked) > 0 {
		return startDelayedRemoval(installation.Folder, locked)
	}
	_ = os.Remove(installation.Folder)
	return nil
}

// removalCommandLine builds the cmd.exe line that waits, deletes the files and removes the folder if it is empty.
func removalCommandLine(folder string, files []string) string {
	parts := []string{cleanupWait}
	for _, file := range files {
		parts = append(parts, "del /f /q "+quoted(file))
	}
	parts = append(parts, "rmdir "+quoted(folder))
	return `cmd.exe /d /c "` + strings.Join(parts, " & ") + `"`
}

// startDelayedRemoval runs the cleanup after this program exits, because a running program cannot delete itself.
func startDelayedRemoval(folder string, files []string) error {
	command := exec.Command("cmd.exe")
	command.Dir = os.TempDir() // Windows cannot remove a folder that a program works in.
	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
		CmdLine:       removalCommandLine(folder, files),
	}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

// ============================
// Main logic
// ============================

// DefaultInstallation returns the install folder, Start menu folder and registry keys of this user.
func DefaultInstallation() (Installation, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return Installation{}, err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return Installation{}, err
	}
	return Installation{
		Folder:       filepath.Join(cache, "Programs", AppName),
		StartMenu:    filepath.Join(config, "Microsoft", "Windows", "Start Menu", "Programs"),
		RunKey:       runKeyPath,
		UninstallKey: uninstallRoot + AppName,
	}, nil
}

func (installation Installation) Holds(program string) bool {
	return strings.EqualFold(filepath.Clean(program), filepath.Clean(installation.Program()))
}

// Version reads the installed version. It is empty when the program is missing.
func (installation Installation) Version() string {
	if _, err := os.Stat(installation.Program()); err != nil {
		return ""
	}
	version, err := readStringValue(installation.UninstallKey, "DisplayVersion")
	if err != nil {
		return ""
	}
	return version
}

func (installation Installation) Install(program, version string) error {
	if err := os.MkdirAll(installation.Folder, 0o755); err != nil {
		return err
	}
	temp, err := copyToTemp(program, installation.Folder)
	if err != nil {
		return err
	}
	if err := installation.replaceProgram(temp); err != nil {
		_ = os.Remove(temp)
		return err
	}
	installation.removeOldPrograms()
	if err := installation.writeUninstallEntry(version); err != nil {
		return err
	}
	return installation.writeShortcut()
}

// Uninstall removes autostart, the shortcut and the uninstall entry, then the program files.
func (installation Installation) Uninstall() error {
	if err := installation.SetAutostart(false); err != nil {
		return err
	}
	if err := os.Remove(installation.shortcutPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := deleteKey(installation.UninstallKey); err != nil {
		return err
	}
	return installation.removeProgramFiles()
}

func (installation Installation) SetAutostart(enabled bool) error {
	if !enabled {
		return deleteValue(installation.RunKey, AppName)
	}
	return setStringValue(installation.RunKey, AppName, quoted(installation.Program())+" "+TrayFlag)
}

func (installation Installation) Autostart() (bool, error) {
	return valueExists(installation.RunKey, AppName)
}
