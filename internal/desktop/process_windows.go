//go:build windows

package desktop

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Supported reports whether this system has the tray, installer and folder picker.
const Supported = true

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procAllocConsole          = kernel32.NewProc("AllocConsole")
	procFreeConsole           = kernel32.NewProc("FreeConsole")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
)

// ============================
// Console
// ============================

// HasConsole is false when Windows opened the program from Explorer, the Start menu or at login.
// The manifest asks for that, and Windows versions before 11 24H2 ignore it and always give a console.
func HasConsole() bool {
	return consoleProcesses() > 0
}

// OwnsConsole reports a console that Windows made for this program alone, so no shell waits in it.
func OwnsConsole() bool {
	return consoleProcesses() == 1
}

func consoleProcesses() int {
	var ids [2]uint32
	count, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	return int(count)
}

func LeaveConsole() {
	_, _, _ = procFreeConsole.Call()
}

// RunInNewConsole opens a terminal window, runs a program in it and returns its exit code.
// The program must be a new process, because this one started without console input and output.
// Closing the window also ends the caller, so a program that must keep running may not call this.
func RunInNewConsole(program string, args ...string) (int, error) {
	if opened, _, err := procAllocConsole.Call(); opened == 0 {
		return 0, err
	}
	defer LeaveConsole()

	commandLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{program}, args...)))
	if err != nil {
		return 0, err
	}
	startup := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	var process windows.ProcessInformation
	if err := windows.CreateProcess(nil, commandLine, nil, nil, false, 0, nil, nil, &startup, &process); err != nil {
		return 0, err
	}
	defer func() { _ = windows.CloseHandle(process.Process) }()
	_ = windows.CloseHandle(process.Thread)
	if _, err := windows.WaitForSingleObject(process.Process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err = windows.GetExitCodeProcess(process.Process, &code)
	return int(code), err
}

// ============================
// Background processes
// ============================

type HiddenProcess struct {
	command *exec.Cmd
}

// StartDetached starts a program that has no console at all and outlives this one.
func StartDetached(program string, args ...string) error {
	command := exec.Command(program, args...)
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

// StartHidden starts a program that keeps running without a window.
func StartHidden(program string, args ...string) (*HiddenProcess, error) {
	command := exec.Command(program, args...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if err := command.Start(); err != nil {
		return nil, err
	}
	return &HiddenProcess{command: command}, nil
}

func (process *HiddenProcess) Wait() int {
	_ = process.command.Wait()
	return process.command.ProcessState.ExitCode()
}

func (process *HiddenProcess) Kill() error {
	return process.command.Process.Kill()
}

// OwnPath returns the path of the running program.
func OwnPath() (string, error) {
	return os.Executable()
}
