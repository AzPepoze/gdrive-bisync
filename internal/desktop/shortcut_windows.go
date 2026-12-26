//go:build windows

package desktop

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

// ============================
// Config
// ============================

const (
	shortcutName        = "Google Drive Sync.lnk"
	shortcutDescription = "Keep folders in sync with Google Drive"
	sFalse              = 1
)

// WScript.Shell is simpler but cannot save a path outside the system's code page, such as a Thai profile name.
var (
	shellLinkClass       = ole.NewGUID("{00021401-0000-0000-C000-000000000046}")
	shellLinkInterface   = ole.NewGUID("{000214F9-0000-0000-C000-000000000046}")
	persistFileInterface = ole.NewGUID("{0000010B-0000-0000-C000-000000000046}")
)

// ============================
// Types
// ============================

// shellLinkMethods is the method table of IShellLinkW, in the order that Windows defines.
type shellLinkMethods struct {
	ole.IUnknownVtbl
	getPath             uintptr
	getIDList           uintptr
	setIDList           uintptr
	getDescription      uintptr
	setDescription      uintptr
	getWorkingDirectory uintptr
	setWorkingDirectory uintptr
	getArguments        uintptr
	setArguments        uintptr
	getHotkey           uintptr
	setHotkey           uintptr
	getShowCmd          uintptr
	setShowCmd          uintptr
	getIconLocation     uintptr
	setIconLocation     uintptr
	setRelativePath     uintptr
	resolve             uintptr
	setPath             uintptr
}

// persistFileMethods is the method table of IPersistFile, in the order that Windows defines.
type persistFileMethods struct {
	ole.IUnknownVtbl
	getClassID    uintptr
	isDirty       uintptr
	load          uintptr
	save          uintptr
	saveCompleted uintptr
	getCurFile    uintptr
}

type shortcut struct {
	link *ole.IUnknown
	file *ole.IDispatch
}

// ============================
// Helpers
// ============================

// initCOM treats S_FALSE (COM already started on this thread) as success, but it still counts as a start to undo.
func initCOM() error {
	err := ole.CoInitialize(0)
	var oleErr *ole.OleError
	if errors.As(err, &oleErr) && oleErr.Code() == sFalse {
		return nil
	}
	return err
}

func withCOM(work func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := initCOM(); err != nil {
		return err
	}
	defer ole.CoUninitialize()
	return work()
}

// callMethod keeps the memory behind its pointer arguments alive during the call.
//
//go:uintptrescapes
func callMethod(method uintptr, args ...uintptr) error {
	result, _, _ := syscall.SyscallN(method, args...)
	if int32(result) < 0 {
		return ole.NewError(result)
	}
	return nil
}

func (shortcut shortcut) linkMethods() *shellLinkMethods {
	return (*shellLinkMethods)(unsafe.Pointer(shortcut.link.RawVTable))
}

func (shortcut shortcut) fileMethods() *persistFileMethods {
	return (*persistFileMethods)(unsafe.Pointer(shortcut.file.RawVTable))
}

func (shortcut shortcut) setText(method uintptr, text string) error {
	pointer, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return err
	}
	return callMethod(method, uintptr(unsafe.Pointer(shortcut.link)), uintptr(unsafe.Pointer(pointer)))
}

func (shortcut shortcut) save(path string) error {
	const remember = 1
	pointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return callMethod(shortcut.fileMethods().save, uintptr(unsafe.Pointer(shortcut.file)), uintptr(unsafe.Pointer(pointer)), remember)
}

func withShortcut(work func(shortcut) error) error {
	return withCOM(func() error {
		link, err := ole.CreateInstance(shellLinkClass, shellLinkInterface)
		if err != nil {
			return err
		}
		defer link.Release()
		file, err := link.QueryInterface(persistFileInterface)
		if err != nil {
			return err
		}
		defer file.Release()
		return work(shortcut{link: link, file: file})
	})
}

// ============================
// Main logic
// ============================

func saveShortcut(path, target, workingDir, description string) error {
	return withShortcut(func(shortcut shortcut) error {
		methods := shortcut.linkMethods()
		if err := shortcut.setText(methods.setPath, target); err != nil {
			return err
		}
		if err := shortcut.setText(methods.setWorkingDirectory, workingDir); err != nil {
			return err
		}
		if err := shortcut.setText(methods.setDescription, description); err != nil {
			return err
		}
		return shortcut.save(path)
	})
}
