//go:build !windows

package desktop

import "os"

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

func RunInNewConsole(string, ...string) error { return ErrUnsupported }

func StartHidden(string, ...string) (*HiddenProcess, error) { return nil, ErrUnsupported }

func OwnPath() (string, error) { return os.Executable() }
