//go:build !windows

package core

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/fsnotify/fsnotify"
)

// eachFolderWatcher adds one watch per folder, because inotify does not watch subfolders.
type eachFolderWatcher struct {
	watcher       *fsnotify.Watcher
	root          string
	ignoreRegexps []*regexp.Regexp
}

func newFolderWatcher(root string, ignoreRegexps []*regexp.Regexp) (folderWatcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	folders := &eachFolderWatcher{watcher: watcher, root: root, ignoreRegexps: ignoreRegexps}
	return folders, watchFolders(watcher, root, root, ignoreRegexps)
}

func (folders *eachFolderWatcher) Events() <-chan fsnotify.Event { return folders.watcher.Events }

func (folders *eachFolderWatcher) Errors() <-chan error { return folders.watcher.Errors }

func (folders *eachFolderWatcher) Close() error { return folders.watcher.Close() }

func (folders *eachFolderWatcher) FolderAppeared(path string) error {
	forgetWatches(folders.watcher, path)
	return watchFolders(folders.watcher, folders.root, path, folders.ignoreRegexps)
}

func watchFolders(watcher *fsnotify.Watcher, localRoot, start string, ignoreRegexps []*regexp.Regexp) error {
	return filepath.Walk(start, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if path != localRoot && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !info.IsDir() {
			return nil
		}
		relativePath, err := filepath.Rel(localRoot, path)
		if err != nil {
			return err
		}
		if shouldIgnorePath(relativePath, ignoreRegexps) {
			return filepath.SkipDir
		}
		return watcher.Add(path)
	})
}

// forgetWatches drops watches on a folder that was renamed to dir, because the old watch still reports under the old path.
func forgetWatches(watcher *fsnotify.Watcher, dir string) {
	for _, watched := range watcher.WatchList() {
		if watched == dir || isDescendant(watched, dir) || !pathExists(watched) {
			_ = watcher.Remove(watched)
		}
	}
}
