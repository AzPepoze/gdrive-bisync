package core

import "github.com/fsnotify/fsnotify"

// folderWatcher reports changes anywhere below one folder.
type folderWatcher interface {
	Events() <-chan fsnotify.Event
	Errors() <-chan error
	// FolderAppeared is called for each new or renamed folder.
	FolderAppeared(path string) error
	Close() error
}
