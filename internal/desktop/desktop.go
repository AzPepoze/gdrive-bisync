// Package desktop talks to the Windows desktop: windows, installing and starting with Windows.
// On other systems every action returns ErrUnsupported.
package desktop

import (
	"errors"
	"path/filepath"
)

const (
	AppName  = "gdrive-bisync"
	TrayFlag = "--tray"
)

var (
	ErrUnsupported = errors.New("this only works on Windows")
	ErrCancelled   = errors.New("cancelled")
)

type Installation struct {
	Folder       string // holds the program
	StartMenu    string // folder for the shortcut
	RunKey       string // registry path below HKEY_CURRENT_USER for starting with Windows
	UninstallKey string // registry path below HKEY_CURRENT_USER for the list of installed apps
}

func (installation Installation) Program() string {
	return filepath.Join(installation.Folder, AppName+".exe")
}
