// Package desktop talks to the Windows desktop: windows, installing and starting with Windows.
// On other systems every action returns ErrUnsupported.
package desktop

import "errors"

const (
	AppName  = "gdrive-bisync"
	TrayFlag = "--tray"
)

var (
	ErrUnsupported = errors.New("this only works on Windows")
	ErrCancelled   = errors.New("cancelled")
)
