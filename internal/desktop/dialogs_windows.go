//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ncruces/zenity"
	"golang.org/x/sys/windows"
)

const httpsPrefix = "https://"

// PickFolder shows a folder dialog and returns ErrCancelled when the user closes it.
func PickFolder(title, start string) (string, error) {
	folder, err := zenity.SelectFile(pickerOptions(title, start)...)
	if errors.Is(err, zenity.ErrCanceled) {
		return "", ErrCancelled
	}
	return folder, err
}

func pickerOptions(title, start string) []zenity.Option {
	terminal := windows.GetForegroundWindow() // Without an owner the dialog can open behind the terminal.
	options := []zenity.Option{zenity.Directory(), zenity.Title(title), zenity.Attach(terminal)}
	if start != "" {
		options = append(options, zenity.Filename(start))
	}
	return options
}

func Notify(title, message string) error {
	return zenity.Notify(message, zenity.Title(title))
}

func ShowError(title, message string) {
	_ = zenity.Error(message, zenity.Title(title))
}

func Confirm(title, message string) bool {
	return zenity.Question(message, zenity.Title(title)) == nil
}

// DownloadsFolder also finds a Downloads folder that the user moved to another place.
func DownloadsFolder() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
}

// Open opens an existing folder or an https link in the default app. Anything else is refused, so no file runs.
func Open(target string) error {
	if !canOpen(target) {
		return fmt.Errorf("refusing to open %q: only folders and https links", target)
	}
	return shellOpen(target)
}

func canOpen(target string) bool {
	return strings.HasPrefix(target, httpsPrefix) || isFolder(target)
}

func isFolder(target string) bool {
	info, err := os.Stat(target)
	return err == nil && info.IsDir()
}

func shellOpen(target string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}
