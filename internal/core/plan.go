package core

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

// ============================
// Types
// ============================

type pathSet map[string]struct{}

type syncPlan struct {
	tasks            []types.SyncTask
	newRemoteFolders []string
	conflicts        []typeConflict
}

// typeConflict is a path that is a file on one side and a folder on the other.
type typeConflict struct {
	path       string
	remoteWins bool
}

type planner struct {
	localFiles    types.LocalFileMap
	remoteFiles   types.DriveFileMap
	metadata      map[string]*types.FileMetadata
	ignoreRegexps []*regexp.Regexp

	unsyncedFolders pathSet
	keptLocal       pathSet
	keptRemote      pathSet
	plan            syncPlan
}

// ============================
// Helpers
// ============================

func (set pathSet) has(path string) bool {
	_, ok := set[path]
	return ok
}

func (set pathSet) covers(path string) bool {
	for current := path; current != "." && current != string(os.PathSeparator); current = filepath.Dir(current) {
		if set.has(current) {
			return true
		}
	}
	return false
}

func (set pathSet) addAncestors(path string) {
	for parent := filepath.Dir(path); parent != "." && parent != string(os.PathSeparator); parent = filepath.Dir(parent) {
		if set.has(parent) {
			return
		}
		set[parent] = struct{}{}
	}
}

func isDescendant(path, folder string) bool {
	return strings.HasPrefix(path, folder+string(os.PathSeparator))
}

// isHeld reports paths at or below an item that can't be synced. They must stay untouched on both sides.
func isHeld(path string, localFiles types.LocalFileMap, remoteFiles types.DriveFileMap) bool {
	for current := path; current != "." && current != string(os.PathSeparator); current = filepath.Dir(current) {
		if local := localFiles[current]; local != nil && local.Unsyncable {
			return true
		}
		if remote := remoteFiles[current]; remote != nil && (remote.Unsyncable || remote.CaseConflict) {
			return true
		}
	}
	return false
}

func (p *planner) allPaths() []string {
	paths := make([]string, 0, len(p.localFiles)+len(p.remoteFiles))
	for path := range p.localFiles {
		paths = append(paths, path)
	}
	for path := range p.remoteFiles {
		if p.localFiles[path] == nil {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func (p *planner) addTask(action types.SyncAction, path string) {
	p.plan.tasks = append(p.plan.tasks, types.SyncTask{Action: action, FilePath: path})
}

func (p *planner) keepParents(path string, onLocal, onRemote bool) {
	if onLocal {
		p.keptLocal.addAncestors(path)
	}
	if onRemote {
		p.keptRemote.addAncestors(path)
	}
}

// ============================
// Planning
// ============================

func planSync(localFiles types.LocalFileMap, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata, ignoreRegexps []*regexp.Regexp, skipped pathSet) syncPlan {
	p := &planner{
		localFiles:      localFiles,
		remoteFiles:     remoteFiles,
		metadata:        metadata,
		ignoreRegexps:   ignoreRegexps,
		unsyncedFolders: make(pathSet),
		keptLocal:       make(pathSet),
		keptRemote:      make(pathSet),
	}
	paths := p.allPaths()
	p.findUnsyncedFolders()

	folders := make([]string, 0)
	conflicts := make([]string, 0)
	for _, path := range paths {
		local, remote := localFiles[path], remoteFiles[path]
		switch {
		case shouldIgnorePath(path, ignoreRegexps):
			continue
		case skipped.covers(path):
			p.keepParents(path, local != nil, remote != nil)
		case isHeld(path, localFiles, remoteFiles):
			if local != nil && remote != nil {
				logger.Warn("Skipping a path that can't be synced, for example a Google Doc or a folder link", "path", path)
			}
			p.keepParents(path, local != nil, remote != nil)
		case local != nil && remote != nil && local.IsDirectory != remote.IsDirectory:
			p.keepParents(path, true, true)
			conflicts = append(conflicts, path)
		case (local != nil && local.IsDirectory) || (remote != nil && remote.IsDirectory):
			p.keepFolderParents(path)
			folders = append(folders, path)
		default:
			p.planFile(path)
		}
	}

	for _, path := range folders {
		p.planFolder(path)
	}
	for _, path := range conflicts {
		p.plan.conflicts = append(p.plan.conflicts, typeConflict{path: path, remoteWins: p.remoteReplacedPath(path)})
	}
	return p.plan
}

func (p *planner) findUnsyncedFolders() {
	for path, local := range p.localFiles {
		if local.IsDirectory && p.remoteFiles[path] == nil && p.metadata[path] == nil {
			p.unsyncedFolders[path] = struct{}{}
		}
	}
}

func (p *planner) planFile(path string) {
	local, remote := p.localFiles[path], p.remoteFiles[path]
	action := determineTaskAction(path, local, remote, p.metadata, p.unsyncedFolders)
	p.keepParents(path, local != nil && action != types.ActionDeleteLocal, remote != nil && action != types.ActionDeleteRemote)
	if action != types.ActionSkipNoChange && action != types.ActionSkipIdentical {
		p.addTask(action, path)
	}
}

func (p *planner) keepFolderParents(path string) {
	local, remote := p.localFiles[path], p.remoteFiles[path]
	if local != nil && remote != nil {
		p.keepParents(path, true, true)
		return
	}
	if local != nil {
		p.keepParents(path, p.unsyncedFolders.has(path), false)
		return
	}
	p.keepParents(path, false, !shouldDeleteRemoteDirectory(path, p.localFiles, p.metadata))
}

// planFolder deletes a folder only when everything known inside it is deleted too.
func (p *planner) planFolder(path string) {
	local, remote := p.localFiles[path], p.remoteFiles[path]
	if local != nil && remote != nil {
		return
	}
	if remote != nil {
		if shouldDeleteRemoteDirectory(path, p.localFiles, p.metadata) && !p.keptRemote.has(path) {
			p.addTask(types.ActionDeleteRemote, path)
			return
		}
		p.addTask(types.ActionCreateLocalFolder, path)
		return
	}
	if p.unsyncedFolders.has(path) {
		p.plan.newRemoteFolders = append(p.plan.newRemoteFolders, path)
		return
	}
	if p.hasRemoteDescendant(path) {
		logger.Warn("Folder missing from remote map but children still present, skipping deletion", "path", path)
		return
	}
	if p.keptLocal.has(path) {
		p.plan.newRemoteFolders = append(p.plan.newRemoteFolders, path)
		return
	}
	p.addTask(types.ActionDeleteLocal, path)
}

func (p *planner) hasRemoteDescendant(folder string) bool {
	for path := range p.remoteFiles {
		if isDescendant(path, folder) {
			return true
		}
	}
	return false
}

// remoteReplacedPath reports a type change made on Drive while the local side stayed as last synced.
func (p *planner) remoteReplacedPath(path string) bool {
	lastSynced := p.metadata[path]
	if lastSynced == nil {
		return false
	}
	local := p.localFiles[path]
	if local.IsDirectory {
		return !hasBaseline(lastSynced) && !p.keptLocal.has(path)
	}
	return hasBaseline(lastSynced) && !localChangedSinceSync(local, lastSynced)
}

// ============================
// Deletions
// ============================

func isDeletion(action types.SyncAction) bool {
	return action == types.ActionDeleteLocal || action == types.ActionDeleteRemote
}

// plannedDeletions lists every deletion, including the ones caused by type conflicts.
func plannedDeletions(plan syncPlan, localFiles types.LocalFileMap, remoteFiles types.DriveFileMap) []types.SyncTask {
	deletions := make([]types.SyncTask, 0)
	seen := make(map[types.SyncTask]struct{})
	add := func(action types.SyncAction, path string) {
		task := types.SyncTask{Action: action, FilePath: path}
		if _, exists := seen[task]; exists {
			return
		}
		seen[task] = struct{}{}
		deletions = append(deletions, task)
	}

	for _, task := range plan.tasks {
		if isDeletion(task.Action) {
			add(task.Action, task.FilePath)
		}
	}
	for _, conflict := range plan.conflicts {
		if conflict.remoteWins {
			add(types.ActionDeleteLocal, conflict.path)
			for path := range localFiles {
				if isDescendant(path, conflict.path) {
					add(types.ActionDeleteLocal, path)
				}
			}
			continue
		}
		add(types.ActionDeleteRemote, conflict.path)
		for path := range remoteFiles {
			if isDescendant(path, conflict.path) {
				add(types.ActionDeleteRemote, path)
			}
		}
	}
	return deletions
}

func withoutDeletions(tasks []types.SyncTask) []types.SyncTask {
	kept := make([]types.SyncTask, 0, len(tasks))
	for _, task := range tasks {
		if !isDeletion(task.Action) {
			kept = append(kept, task)
		}
	}
	return kept
}

// withoutCountedFolders drops folders whose deleted content is counted item by item.
func withoutCountedFolders(tasks []types.SyncTask) []types.SyncTask {
	parents := map[types.SyncAction]pathSet{
		types.ActionDeleteLocal:  make(pathSet),
		types.ActionDeleteRemote: make(pathSet),
	}
	for _, task := range tasks {
		if isDeletion(task.Action) {
			parents[task.Action].addAncestors(task.FilePath)
		}
	}
	counted := make([]types.SyncTask, 0, len(tasks))
	for _, task := range tasks {
		if isDeletion(task.Action) && parents[task.Action].has(task.FilePath) {
			continue
		}
		counted = append(counted, task)
	}
	return counted
}

// recordIdenticalFiles saves equal files as synced, so a later change on one side is recognised.
func recordIdenticalFiles(localFiles types.LocalFileMap, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
	for path, local := range localFiles {
		remote := remoteFiles[path]
		if remote == nil || local.MD5Checksum == "" || local.MD5Checksum != remote.MD5Checksum {
			continue
		}
		upsertRemoteMetadata(metadata, path, remote.MD5Checksum)
	}
}
