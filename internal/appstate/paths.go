package appstate

import (
	"os"
	"path/filepath"
)

type Paths struct {
	Directory   string
	LockFile    string
	StatusFile  string
	PauseFile   string
	EventsFile  string
	SyncNowFile string
	DryRunFile  string
	UpdateFile  string
	StopFile    string
	RestartFile string
}

func PathsIn(directory string) Paths {
	return Paths{
		Directory:   directory,
		LockFile:    filepath.Join(directory, "instance.lock"),
		StatusFile:  filepath.Join(directory, "status.json"),
		PauseFile:   filepath.Join(directory, "paused"),
		EventsFile:  filepath.Join(directory, "events.jsonl"),
		SyncNowFile: filepath.Join(directory, "sync-now"),
		DryRunFile:  filepath.Join(directory, "dry-run"),
		UpdateFile:  filepath.Join(directory, "update.json"),
		StopFile:    filepath.Join(directory, "stop"),
		RestartFile: filepath.Join(directory, "restart"),
	}
}

func (paths Paths) EnsureDirectory() error {
	return os.MkdirAll(paths.Directory, 0700)
}
