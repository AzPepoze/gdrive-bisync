//go:build windows

package core

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"unsafe"

	"github.com/fsnotify/fsnotify"
	"golang.org/x/sys/windows"

	"gdrive-bisync/internal/services/logger"
)

// ============================
// Config
// ============================

const (
	changeBufferSize = 64 * 1024
	changeFilter     = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_LAST_WRITE
	shareEverything  = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE
)

var changeOperations = map[uint32]fsnotify.Op{
	windows.FILE_ACTION_ADDED:            fsnotify.Create,
	windows.FILE_ACTION_REMOVED:          fsnotify.Remove,
	windows.FILE_ACTION_MODIFIED:         fsnotify.Write,
	windows.FILE_ACTION_RENAMED_OLD_NAME: fsnotify.Rename,
	windows.FILE_ACTION_RENAMED_NEW_NAME: fsnotify.Create,
}

// ============================
// Types
// ============================

// wholeTreeWatcher uses one watch for the folder and everything below it.
// A watch on each subfolder would keep it open, and then nobody can rename its parent folder.
type wholeTreeWatcher struct {
	root    string
	folder  windows.Handle
	changed windows.Handle
	closing windows.Handle
	stopped chan struct{}
	done    chan struct{}
	events  chan fsnotify.Event
	errors  chan error
	buffer  []byte
}

// ============================
// Setup
// ============================

func newFolderWatcher(root string, _ []*regexp.Regexp) (folderWatcher, error) {
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	folder, err := windows.CreateFile(path, windows.FILE_LIST_DIRECTORY, shareEverything, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, os.NewSyscallError("CreateFile", err)
	}
	changed, changedErr := windows.CreateEvent(nil, 1, 0, nil)
	closing, closingErr := windows.CreateEvent(nil, 1, 0, nil)
	if err := errors.Join(changedErr, closingErr); err != nil {
		closeHandles(folder, changed, closing)
		return nil, err
	}
	watcher := &wholeTreeWatcher{
		root:    root,
		folder:  folder,
		changed: changed,
		closing: closing,
		stopped: make(chan struct{}),
		done:    make(chan struct{}),
		events:  make(chan fsnotify.Event),
		errors:  make(chan error),
		buffer:  make([]byte, changeBufferSize),
	}
	overlapped := &windows.Overlapped{HEvent: changed}
	if err := watcher.request(overlapped); err != nil {
		closeHandles(folder, changed, closing)
		return nil, err
	}
	go watcher.read(overlapped)
	return watcher, nil
}

func closeHandles(handles ...windows.Handle) {
	for _, handle := range handles {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
	}
}

// ============================
// Reading
// ============================

func (watcher *wholeTreeWatcher) request(overlapped *windows.Overlapped) error {
	if err := windows.ResetEvent(watcher.changed); err != nil {
		return err
	}
	err := windows.ReadDirectoryChanges(watcher.folder, &watcher.buffer[0], uint32(len(watcher.buffer)), true, changeFilter, nil, overlapped, 0)
	return os.NewSyscallError("ReadDirectoryChanges", err)
}

func (watcher *wholeTreeWatcher) read(overlapped *windows.Overlapped) {
	defer close(watcher.done)
	defer close(watcher.events)
	for {
		size, open, err := watcher.wait(overlapped)
		if !open {
			return
		}
		if err != nil {
			watcher.reportError(err)
			return
		}
		if size == 0 {
			logger.Warn("Too many local changes at once, the next sync finds the rest")
		}
		if !watcher.sendAll(size) {
			watcher.cancel(overlapped)
			return
		}
		if err := watcher.request(overlapped); err != nil {
			watcher.reportError(err)
			return
		}
	}
}

func (watcher *wholeTreeWatcher) wait(overlapped *windows.Overlapped) (size uint32, open bool, err error) {
	signaled, err := windows.WaitForMultipleObjects([]windows.Handle{watcher.closing, watcher.changed}, false, windows.INFINITE)
	if err != nil {
		return 0, true, err
	}
	if signaled == windows.WAIT_OBJECT_0 {
		watcher.cancel(overlapped)
		return 0, false, nil
	}
	err = windows.GetOverlappedResult(watcher.folder, overlapped, &size, false)
	return size, true, err
}

// cancel waits until Windows no longer writes into the buffer.
func (watcher *wholeTreeWatcher) cancel(overlapped *windows.Overlapped) {
	if err := windows.CancelIoEx(watcher.folder, overlapped); err != nil {
		return
	}
	var size uint32
	_ = windows.GetOverlappedResult(watcher.folder, overlapped, &size, true)
}

func (watcher *wholeTreeWatcher) sendAll(size uint32) bool {
	for offset := uint32(0); offset < size; {
		change := (*windows.FileNotifyInformation)(unsafe.Pointer(&watcher.buffer[offset]))
		name := windows.UTF16ToString(unsafe.Slice(&change.FileName, change.FileNameLength/2))
		event := fsnotify.Event{Name: filepath.Join(watcher.root, name), Op: changeOperations[change.Action]}
		if !watcher.send(event) {
			return false
		}
		if change.NextEntryOffset == 0 {
			return true
		}
		offset += change.NextEntryOffset
	}
	return true
}

func (watcher *wholeTreeWatcher) send(event fsnotify.Event) bool {
	select {
	case watcher.events <- event:
		return true
	case <-watcher.stopped:
		return false
	}
}

func (watcher *wholeTreeWatcher) reportError(err error) {
	select {
	case watcher.errors <- err:
	case <-watcher.stopped:
	}
}

// ============================
// Interface
// ============================

func (watcher *wholeTreeWatcher) Events() <-chan fsnotify.Event { return watcher.events }

func (watcher *wholeTreeWatcher) Errors() <-chan error { return watcher.errors }

func (watcher *wholeTreeWatcher) FolderAppeared(string) error { return nil }

func (watcher *wholeTreeWatcher) Close() error {
	close(watcher.stopped)
	err := windows.SetEvent(watcher.closing)
	<-watcher.done
	closeHandles(watcher.folder, watcher.changed, watcher.closing)
	return err
}
