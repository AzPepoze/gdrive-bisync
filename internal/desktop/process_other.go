//go:build !windows

package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
)

const Supported = false

type HiddenProcess struct{}

func (*HiddenProcess) Wait() int   { return 0 }
func (*HiddenProcess) Kill() error { return ErrUnsupported }

func HasConsole() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func OwnsConsole() bool { return false }

func LeaveConsole() {}

func RunInNewConsole(string, ...string) (int, error) { return 0, ErrUnsupported }

func StartDetached(string, ...string) error { return ErrUnsupported }

func StartHidden(string, ...string) (*HiddenProcess, error) { return nil, ErrUnsupported }

func OwnPath() (string, error) { return os.Executable() }

func DefaultInstallation() (Installation, error) { return Installation{}, ErrUnsupported }

func (Installation) Holds(string) bool { return false }

func (Installation) Version() string { return "" }

func (Installation) Install(string, string) error { return ErrUnsupported }

func (Installation) Uninstall() error { return ErrUnsupported }

func (Installation) SetAutostart(bool) error { return ErrUnsupported }

func (Installation) Autostart() (bool, error) { return false, ErrUnsupported }

func PickFolder(string, string) (string, error) { return "", ErrUnsupported }

func Notify(string, string) error { return ErrUnsupported }

func Open(target string) error { return exec.Command("xdg-open", target).Start() }

func ShowError(string, string) {}

func Confirm(string, string) bool { return false }

func DownloadsFolder() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Downloads"), err
}
