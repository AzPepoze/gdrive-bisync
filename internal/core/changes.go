package core

import (
	"context"
	"path/filepath"
	"regexp"

	"google.golang.org/api/drive/v3"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

const myDriveAlias = "root"

// resolveRootFolderID turns the "root" alias into the real ID, because Drive changes only name the real ID.
func resolveRootFolderID(ctx context.Context, driveService api.DriveClient, folderID string) (string, error) {
	if folderID != myDriveAlias {
		return folderID, nil
	}
	root, err := driveService.GetFile(ctx, folderID)
	if err != nil {
		return "", err
	}
	return root.ID, nil
}

type changeApplier struct {
	remoteFiles   types.DriveFileMap
	pathByID      map[string]string
	rootFolderID  string
	ignoreRegexps []*regexp.Regexp
	needsFullScan bool
}

// applyChanges updates the remote file list. It returns true when the changes alone can't describe
// the new state, for example a folder that moved, and Drive has to be scanned in full.
// Metadata stays untouched: it is the proof that a path was synced before.
func applyChanges(changes []*drive.Change, remoteFiles types.DriveFileMap, rootFolderID string, ignoreRegexps []*regexp.Regexp) bool {
	applier := &changeApplier{
		remoteFiles:   remoteFiles,
		pathByID:      make(map[string]string, len(remoteFiles)),
		rootFolderID:  rootFolderID,
		ignoreRegexps: ignoreRegexps,
	}
	for path, file := range remoteFiles {
		applier.pathByID[file.ID] = path
	}

	latest := latestChanges(changes)
	applier.needsFullScan = applier.mayTouchHiddenFolder(latest)
	for _, change := range latest {
		if isRemoval(change) {
			applier.remove(change.FileId)
		}
	}
	previous := applier.detachChangedFiles(latest)
	for _, change := range latest {
		if !isRemoval(change) && change.File != nil {
			applier.place(change.File, previous[change.FileId])
		}
	}
	return applier.needsFullScan
}

// mayTouchHiddenFolder reports changes that may belong to a folder missing from the list,
// because the list keeps only one of several folders with the same name.
func (applier *changeApplier) mayTouchHiddenFolder(changes []*drive.Change) bool {
	if !hasDuplicateFolder(applier.remoteFiles) {
		return false
	}
	for _, change := range changes {
		if _, known := applier.pathByID[change.FileId]; known {
			continue
		}
		if isRemoval(change) || change.File == nil {
			return true
		}
		if _, inScope := applier.pathFor(change.File); !inScope {
			return true
		}
	}
	return false
}

func hasDuplicateFolder(remoteFiles types.DriveFileMap) bool {
	for _, file := range remoteFiles {
		if file.IsDirectory && file.HasDuplicate {
			return true
		}
	}
	return false
}

func isRemoval(change *drive.Change) bool {
	return change.Removed || (change.File != nil && change.File.Trashed)
}

func isFolder(file *drive.File) bool {
	return api.BuildDriveFile("", file).IsDirectory
}

func latestChanges(changes []*drive.Change) []*drive.Change {
	lastIndex := make(map[string]int, len(changes))
	for index, change := range changes {
		lastIndex[change.FileId] = index
	}
	latest := make([]*drive.Change, 0, len(lastIndex))
	for index, change := range changes {
		if lastIndex[change.FileId] == index {
			latest = append(latest, change)
		}
	}
	return latest
}

func (applier *changeApplier) remove(fileID string) {
	path, known := applier.pathByID[fileID]
	if !known {
		return
	}
	removed := applier.remoteFiles[path]
	logger.Debug("Applying remote deletion", "path", path)
	applier.needsFullScan = applier.needsFullScan || removed.HasDuplicate
	delete(applier.remoteFiles, path)
	delete(applier.pathByID, fileID)
	if !removed.IsDirectory {
		return
	}
	for childPath, child := range applier.remoteFiles {
		if isDescendant(childPath, path) {
			delete(applier.remoteFiles, childPath)
			delete(applier.pathByID, child.ID)
		}
	}
}

// detachChangedFiles takes changed files out first, so files that swap names don't replace each other.
func (applier *changeApplier) detachChangedFiles(changes []*drive.Change) map[string]*types.DriveFile {
	detached := make(map[string]*types.DriveFile)
	for _, change := range changes {
		path, known := applier.pathByID[change.FileId]
		if !known || change.File == nil || applier.remoteFiles[path].IsDirectory {
			continue
		}
		detached[change.FileId] = applier.remoteFiles[path]
		delete(applier.remoteFiles, path)
		delete(applier.pathByID, change.FileId)
	}
	return detached
}

func (applier *changeApplier) place(file *drive.File, previous *types.DriveFile) {
	currentPath, isKnownFolder := applier.pathByID[file.Id]
	newPath, inScope := applier.pathFor(file)
	if !inScope {
		if isKnownFolder || previous != nil {
			logger.Debug("Known Drive item left the synced folder", "fileId", file.Id)
			applier.needsFullScan = true
		}
		return
	}
	if isFolder(file) {
		if !isKnownFolder || currentPath != newPath {
			applier.needsFullScan = applier.needsFullScan || isKnownFolder || !shouldIgnorePath(newPath, applier.ignoreRegexps)
		}
		return
	}

	entry := api.BuildDriveFile(newPath, file)
	if previous != nil && previous.HasDuplicate {
		if previous.Path != newPath {
			applier.needsFullScan = true
		}
		entry.HasDuplicate = previous.Path == newPath
	}
	if shouldIgnorePath(newPath, applier.ignoreRegexps) {
		return
	}
	applier.remoteFiles.Merge(newPath, entry)
	applier.pathByID[applier.remoteFiles[newPath].ID] = newPath
}

func (applier *changeApplier) pathFor(file *drive.File) (string, bool) {
	if len(file.Parents) == 0 || !api.IsUsableName(file.Name) {
		return "", false
	}
	parentID := file.Parents[0]
	if parentID == applier.rootFolderID {
		return file.Name, true
	}
	parentPath, known := applier.pathByID[parentID]
	if !known {
		return "", false
	}
	return filepath.Join(parentPath, file.Name), true
}
