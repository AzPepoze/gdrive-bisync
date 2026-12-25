package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

// ============================
// Types
// ============================

type remoteSnapshot map[string]string

type pendingMove struct {
	oldPath string
	newPath string
	isDir   bool
}

type moveResult struct {
	task types.SyncTask
	err  error
}

type moveRun struct {
	ctx          context.Context
	driveService api.DriveClient
	cfg          *config.Config
	localRoot    string
	localFiles   types.LocalFileMap
	remoteFiles  types.DriveFileMap
	metadata     map[string]*types.FileMetadata
	dryRun       bool
	skipped      pathSet
	results      []moveResult
	// needsFullScan is set when a local rename failed, so the next sync rebuilds Drive state and retries it.
	needsFullScan bool
}

// ============================
// Helpers
// ============================

func sortedKeys[V any](entries map[string]V) []string {
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func pathDepth(path string) int {
	return strings.Count(path, string(os.PathSeparator))
}

func sortByDepth(paths []string) {
	sort.Slice(paths, func(i, j int) bool {
		if pathDepth(paths[i]) != pathDepth(paths[j]) {
			return pathDepth(paths[i]) < pathDepth(paths[j])
		}
		return paths[i] < paths[j]
	})
}

func pathExists(absolutePath string) bool {
	_, err := os.Lstat(absolutePath)
	return err == nil
}

func existsWithinRoot(root, relativePath string) bool {
	absolutePath, err := localPathWithinRoot(root, relativePath)
	if err != nil {
		return false
	}
	return pathExists(absolutePath)
}

func renamePathKeys[V any](entries map[string]V, oldPath, newPath string) []string {
	renamed := make(map[string]V)
	for path, value := range entries {
		if path == oldPath || isDescendant(path, oldPath) {
			renamed[newPath+path[len(oldPath):]] = value
			delete(entries, path)
		}
	}
	keys := make([]string, 0, len(renamed))
	for path, value := range renamed {
		entries[path] = value
		keys = append(keys, path)
	}
	return keys
}

func commonSuffixLen(first, second string) int {
	firstParts := strings.Split(first, string(os.PathSeparator))
	secondParts := strings.Split(second, string(os.PathSeparator))
	count := 0
	for i, j := len(firstParts)-1, len(secondParts)-1; i >= 0 && j >= 0 && firstParts[i] == secondParts[j]; i, j = i-1, j-1 {
		count++
	}
	return count
}

func bestMatch(oldPath string, candidates []string) string {
	best := ""
	bestSameName, bestSuffix := false, -1
	for _, candidate := range candidates {
		sameName := filepath.Base(candidate) == filepath.Base(oldPath)
		suffix := commonSuffixLen(candidate, oldPath)
		if best == "" || (sameName && !bestSameName) || (sameName == bestSameName && suffix > bestSuffix) {
			best, bestSameName, bestSuffix = candidate, sameName, suffix
		}
	}
	return best
}

func comesBefore(first, second pendingMove) bool {
	if first.isDir != second.isDir {
		return first.isDir
	}
	if pathDepth(first.oldPath) != pathDepth(second.oldPath) {
		return pathDepth(first.oldPath) < pathDepth(second.oldPath)
	}
	return first.oldPath < second.oldPath
}

// ============================
// Run
// ============================

func snapshotRemotePaths(remoteFiles types.DriveFileMap) remoteSnapshot {
	snapshot := make(remoteSnapshot, len(remoteFiles))
	for path, file := range remoteFiles {
		if file != nil && file.ID != "" {
			snapshot[file.ID] = path
		}
	}
	return snapshot
}

func newMoveRun(
	ctx context.Context,
	driveService api.DriveClient,
	cfg *config.Config,
	localRoot string,
	localFiles types.LocalFileMap,
	remoteFiles types.DriveFileMap,
	metadata map[string]*types.FileMetadata,
	dryRun bool,
) *moveRun {
	return &moveRun{
		ctx:          ctx,
		driveService: driveService,
		cfg:          cfg,
		localRoot:    localRoot,
		localFiles:   localFiles,
		remoteFiles:  remoteFiles,
		metadata:     metadata,
		dryRun:       dryRun,
		skipped:      make(pathSet),
	}
}

func (run *moveRun) movedTasks() []types.SyncTask {
	tasks := make([]types.SyncTask, 0, len(run.results))
	for _, result := range run.results {
		tasks = append(tasks, result.task)
	}
	return tasks
}

func (run *moveRun) reportCompletions(callback func(task types.SyncTask, err error)) {
	if callback == nil {
		return
	}
	for _, result := range run.results {
		callback(result.task, result.err)
	}
}

func (run *moveRun) err() error {
	errs := make([]error, 0)
	for _, result := range run.results {
		if result.err != nil {
			errs = append(errs, result.err)
		}
	}
	return errors.Join(errs...)
}

func (run *moveRun) record(task types.SyncTask, err error) {
	run.results = append(run.results, moveResult{task: task, err: err})
}

// Both paths stay untouched this cycle, so the planner neither deletes nor uploads them.
func (run *moveRun) fail(task types.SyncTask, err error) {
	logger.Error("Move failed, both paths are left alone until the next sync", "from", task.FilePath, "to", task.NewPath, "error", err)
	run.skipped[task.FilePath] = struct{}{}
	run.skipped[task.NewPath] = struct{}{}
	run.record(task, fmt.Errorf("move %s to %s: %w", task.FilePath, task.NewPath, err))
}

func (run *moveRun) canMove(path string) bool {
	return !shouldIgnorePath(path, run.cfg.IgnoreRegexps) && !run.skipped.covers(path) && !isHeld(path, run.localFiles, run.remoteFiles)
}

func (run *moveRun) renameLocalState(oldPath, newPath string) {
	for _, path := range renamePathKeys(run.localFiles, oldPath, newPath) {
		run.localFiles[path].Path = path
	}
	renamePathKeys(run.metadata, oldPath, newPath)
}

// restoreRemotePath puts a Drive item that was not moved on disk back under its old path, with its children.
func (run *moveRun) restoreRemotePath(fromPath, toPath string) {
	for _, path := range renamePathKeys(run.remoteFiles, fromPath, toPath) {
		run.remoteFiles[path].Path = path
	}
}

func (run *moveRun) logDryRun(task types.SyncTask) {
	if run.dryRun {
		logger.Info(fmt.Sprintf("[DRY-RUN] %s: %s -> %s", task.Action.String(), task.FilePath, task.NewPath))
	}
}

func (run *moveRun) renameRemoteState(oldPath, newPath string) {
	for _, path := range renamePathKeys(run.remoteFiles, oldPath, newPath) {
		run.remoteFiles[path].Path = path
	}
	renamePathKeys(run.metadata, oldPath, newPath)
}

// ============================
// Drive to computer
// ============================

func (run *moveRun) applyRemoteMoves(before remoteSnapshot) {
	moves := detectRemoteMoves(before, run.remoteFiles)
	for index := range moves {
		move := &moves[index]
		if move.oldPath == move.newPath || !run.eligibleRemoteMove(*move) {
			continue
		}
		if !run.moveLocalPath(*move) {
			continue
		}
		if move.isDir {
			translateDescendants(moves[index+1:], move.oldPath, move.newPath)
		}
	}
}

func detectRemoteMoves(before remoteSnapshot, remoteFiles types.DriveFileMap) []pendingMove {
	pathByID := make(map[string]string, len(remoteFiles))
	for path, file := range remoteFiles {
		if file != nil && file.ID != "" {
			pathByID[file.ID] = path
		}
	}
	moves := make([]pendingMove, 0)
	for fileID, oldPath := range before {
		newPath, found := pathByID[fileID]
		if !found || newPath == oldPath {
			continue
		}
		moves = append(moves, pendingMove{oldPath: oldPath, newPath: newPath, isDir: remoteFiles[newPath].IsDirectory})
	}
	sort.Slice(moves, func(i, j int) bool { return comesBefore(moves[i], moves[j]) })
	return moves
}

// Children are translated to their new paths so that they are not moved a second time.
func translateDescendants(moves []pendingMove, oldFolder, newFolder string) {
	for index := range moves {
		if isDescendant(moves[index].oldPath, oldFolder) {
			moves[index].oldPath = newFolder + moves[index].oldPath[len(oldFolder):]
		}
	}
}

func (run *moveRun) eligibleRemoteMove(move pendingMove) bool {
	if !run.canMove(move.oldPath) || !run.canMove(move.newPath) {
		return false
	}
	remote := run.remoteFiles[move.newPath]
	if remote == nil || remote.HasDuplicate {
		return false
	}
	if move.isDir {
		return run.metadata[move.oldPath] != nil
	}
	return hasBaseline(run.metadata[move.oldPath])
}

func (run *moveRun) moveLocalPath(move pendingMove) bool {
	oldExists := existsWithinRoot(run.localRoot, move.oldPath)
	newExists := existsWithinRoot(run.localRoot, move.newPath)
	if oldExists == newExists {
		return false
	}
	task := types.SyncTask{Action: types.ActionMoveLocal, FilePath: move.oldPath, NewPath: move.newPath}
	run.logDryRun(task)
	if oldExists && !run.dryRun {
		if err := run.renameOnDisk(move.oldPath, move.newPath); err != nil {
			run.restoreRemotePath(move.newPath, move.oldPath)
			run.needsFullScan = true
			run.fail(task, err)
			return false
		}
	}
	run.renameLocalState(move.oldPath, move.newPath)
	run.record(task, nil)
	return true
}

func (run *moveRun) renameOnDisk(oldPath, newPath string) error {
	oldAbsolute, err := localPathWithinRoot(run.localRoot, oldPath)
	if err != nil {
		return err
	}
	newAbsolute, err := localPathWithinRoot(run.localRoot, newPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(newAbsolute), 0755); err != nil {
		return err
	}
	logger.Info("Renaming local item to match Drive", "from", oldPath, "to", newPath)
	return os.Rename(oldAbsolute, newAbsolute)
}

// ============================
// Computer to Drive
// ============================

func (run *moveRun) applyLocalMoves() {
	run.moveGoneFolders()
	run.moveGoneFiles()
}

func (run *moveRun) moveGoneFolders() {
	paths := sortedKeys(run.metadata)
	sortByDepth(paths)
	for _, oldPath := range paths {
		if !run.isGoneFolder(oldPath) {
			continue
		}
		if newPath := run.matchFolder(oldPath); newPath != "" {
			run.moveRemote(oldPath, newPath)
		}
	}
}

func (run *moveRun) moveGoneFiles() {
	newByChecksum := run.newFilesByChecksum()
	for _, oldPath := range sortedKeys(run.metadata) {
		if !run.isGoneFile(oldPath) {
			continue
		}
		lastSynced := run.metadata[oldPath]
		if newPath := run.matchFile(oldPath, lastSynced, newByChecksum[lastSynced.LocalMD5Checksum]); newPath != "" {
			run.moveRemote(oldPath, newPath)
		}
	}
}

func (run *moveRun) isGoneFile(path string) bool {
	local, remote, lastSynced := run.localFiles[path], run.remoteFiles[path], run.metadata[path]
	return local == nil && remote != nil && !remote.IsDirectory && !remote.HasDuplicate &&
		hasBaseline(lastSynced) && lastSynced.LocalMD5Checksum != "" && run.canMove(path)
}

func (run *moveRun) isGoneFolder(path string) bool {
	local, remote := run.localFiles[path], run.remoteFiles[path]
	return local == nil && remote != nil && remote.IsDirectory && !remote.HasDuplicate &&
		run.metadata[path] != nil && run.canMove(path)
}

func (run *moveRun) isNewFile(path string) bool {
	local, remote, lastSynced := run.localFiles[path], run.remoteFiles[path], run.metadata[path]
	return local != nil && !local.IsDirectory && remote == nil && !hasBaseline(lastSynced) &&
		local.MD5Checksum != "" && lastSynced != nil && run.canMove(path)
}

func (run *moveRun) isNewFolder(path string) bool {
	local := run.localFiles[path]
	return local != nil && local.IsDirectory && run.remoteFiles[path] == nil && run.metadata[path] == nil && run.canMove(path)
}

func (run *moveRun) newFilesByChecksum() map[string][]string {
	index := make(map[string][]string)
	for _, path := range sortedKeys(run.localFiles) {
		if run.isNewFile(path) {
			checksum := run.localFiles[path].MD5Checksum
			index[checksum] = append(index[checksum], path)
		}
	}
	return index
}

func (run *moveRun) matchFile(oldPath string, lastSynced *types.FileMetadata, candidates []string) string {
	fitting := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if !run.isNewFile(candidate) || run.metadata[candidate].LocalSize != lastSynced.LocalSize {
			continue
		}
		if lastSynced.LocalMD5Checksum == emptyFileMD5 && filepath.Base(candidate) != filepath.Base(oldPath) {
			continue
		}
		fitting = append(fitting, candidate)
	}
	return bestMatch(oldPath, fitting)
}

func (run *moveRun) matchFolder(oldPath string) string {
	synced := run.syncedFilesUnder(oldPath)
	if len(synced) == 0 {
		return ""
	}
	candidates := make([]string, 0)
	for _, candidate := range sortedKeys(run.localFiles) {
		if candidate == oldPath || isDescendant(candidate, oldPath) || !run.isNewFolder(candidate) {
			continue
		}
		if run.holdsSyncedFiles(oldPath, candidate, synced) {
			candidates = append(candidates, candidate)
		}
	}
	return bestMatch(oldPath, candidates)
}

func (run *moveRun) syncedFilesUnder(folder string) []string {
	synced := make([]string, 0)
	for path, lastSynced := range run.metadata {
		if isDescendant(path, folder) && hasBaseline(lastSynced) {
			synced = append(synced, path)
		}
	}
	sort.Strings(synced)
	return synced
}

func (run *moveRun) holdsSyncedFiles(oldFolder, newFolder string, synced []string) bool {
	for _, path := range synced {
		relativePath := path[len(oldFolder)+1:]
		local := run.localFiles[filepath.Join(newFolder, relativePath)]
		if local == nil || local.IsDirectory || local.MD5Checksum == "" || local.MD5Checksum != run.metadata[path].LocalMD5Checksum {
			return false
		}
	}
	return true
}

func (run *moveRun) moveRemote(oldPath, newPath string) {
	task := types.SyncTask{Action: types.ActionMoveRemote, FilePath: oldPath, NewPath: newPath}
	if err := run.moveOnDrive(oldPath, newPath); err != nil {
		run.fail(task, err)
		return
	}
	run.logDryRun(task)
	run.renameRemoteState(oldPath, newPath)
	run.record(task, nil)
}

func (run *moveRun) moveOnDrive(oldPath, newPath string) error {
	if err := run.createMissingParents(newPath); err != nil {
		return err
	}
	if run.dryRun {
		return nil
	}
	oldParentID, newParentID, err := run.parentFolderIDs(oldPath, newPath)
	if err != nil {
		return err
	}
	logger.Info("Moving on Drive", "from", oldPath, "to", newPath)
	_, err = run.driveService.MoveRemoteFile(run.ctx, run.remoteFiles[oldPath].ID, filepath.Base(newPath), oldParentID, newParentID)
	return err
}

func (run *moveRun) parentFolderIDs(oldPath, newPath string) (string, string, error) {
	oldParentID, found := resolveRemoteParentFolderID(oldPath, run.remoteFiles, run.cfg.RemoteFolderID)
	if !found {
		return "", "", fmt.Errorf("remote parent of %s is missing", oldPath)
	}
	newParentID, found := resolveRemoteParentFolderID(newPath, run.remoteFiles, run.cfg.RemoteFolderID)
	if !found {
		return "", "", fmt.Errorf("remote parent of %s is missing", newPath)
	}
	return oldParentID, newParentID, nil
}

func (run *moveRun) createMissingParents(newPath string) error {
	folders := make([]string, 0)
	for parent := filepath.Dir(newPath); parent != "." && parent != string(os.PathSeparator); parent = filepath.Dir(parent) {
		if run.remoteFiles[parent] != nil {
			break
		}
		folders = append(folders, parent)
	}
	if len(folders) == 0 {
		return nil
	}
	sortByDepth(folders)
	return createRemoteFolders(run.ctx, run.driveService, folders, run.remoteFiles, run.metadata, run.cfg.RemoteFolderID, run.dryRun)
}
