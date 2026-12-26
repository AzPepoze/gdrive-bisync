package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/store"
	"gdrive-bisync/internal/types"
	"gdrive-bisync/internal/utils"
)

// Sync runs one cycle. When ctx ends it stops after the files in progress and saves what is done.
func Sync(
	ctx context.Context,
	driveService api.DriveClient,
	remoteFiles types.DriveFileMap,
	metadata map[string]*types.FileMetadata,
	cfg *config.Config,
	pageToken *string,
	dbStore *store.Store,
	sharedState *SharedState,
	options SyncOptions,
) error {
	if pageToken == nil {
		return fmt.Errorf("page token pointer is required")
	}
	if options.DryRun {
		remoteFiles = cloneRemoteFiles(remoteFiles)
		metadata = cloneMetadata(metadata)
		dbStore = nil
	}
	resolvedLocalPath, err := ensureSyncRoot(cfg, !options.DryRun)
	if err != nil {
		return err
	}

	logger.Info("Starting sync cycle...")

	localFiles, err := scanLocalFiles(resolvedLocalPath, cfg, metadata)
	if err != nil {
		return err
	}
	remotePathsBeforeRefresh := snapshotRemotePaths(remoteFiles)
	if err := refreshRemoteState(ctx, driveService, remoteFiles, cfg, pageToken); err != nil {
		return err
	}
	if options.OnInventory != nil {
		options.OnInventory(len(localFiles), len(remoteFiles))
	}

	useOneSpelling(localFiles, remoteFiles, metadata)

	moves := newMoveRun(ctx, driveService, cfg, resolvedLocalPath, localFiles, remoteFiles, metadata, options.DryRun)
	moves.applyRemoteMoves(remotePathsBeforeRefresh)
	if moves.needsFullScan {
		*pageToken = ""
	}
	pruneOrphanMetadata(localFiles, remoteFiles, metadata)
	initializeFolderMetadata(localFiles, remoteFiles, metadata)
	recordIdenticalFiles(localFiles, remoteFiles, metadata)
	moves.applyLocalMoves()

	plan := planSync(localFiles, remoteFiles, metadata, cfg.IgnoreRegexps, moves.skipped)
	deletions := plannedDeletions(plan, localFiles, remoteFiles)
	remoteDuplicates := duplicatePaths(remoteFiles)
	limitErr := validateDeletionSafety(deletions, localFiles, remoteFiles, cfg, options.AllowUnsafeDeletes)

	var conflictErr error
	if limitErr == nil && len(plan.conflicts) > 0 {
		conflictErr = resolveTypeConflicts(ctx, driveService, resolvedLocalPath, plan.conflicts, localFiles, remoteFiles, metadata, options.DryRun)
		plan = planSync(localFiles, remoteFiles, metadata, cfg.IgnoreRegexps, moves.skipped)
	}
	if limitErr != nil && !options.DryRun {
		plan.tasks = withoutDeletions(plan.tasks)
	}

	tasks := collapseDeletionSubtrees(plan.tasks, localFiles, remoteFiles)
	reported := append(moves.movedTasks(), tasks...)
	if options.OnPlan != nil {
		options.OnPlan(len(reported))
	}
	if options.OnTasks != nil {
		options.OnTasks(reported)
	}
	moves.reportCompletions(options.OnTaskComplete)

	trashesDuplicate := limitErr == nil && trashesOneOfDuplicates(deletions, remoteDuplicates)
	folderErr := createRemoteFolders(ctx, driveService, plan.newRemoteFolders, remoteFiles, metadata, cfg.RemoteFolderID, options.DryRun)
	var tasksErr error
	if folderErr == nil || !api.IsConnectionError(folderErr) {
		executor := NewExecutor(driveService, remoteFiles, metadata, cfg, resolvedLocalPath, sharedState, options.DryRun)
		executor.SetTaskCompleteCallback(options.OnTaskComplete)
		tasksErr = executor.ExecuteTasks(ctx, tasks)
	}

	if trashesDuplicate && !options.DryRun {
		logger.Info("Trashed one of several Drive items with the same name. The next sync scans Drive in full to find the others.")
		*pageToken = ""
	}

	// The state describes each finished item, so it is saved even when other items failed.
	var saveErr error
	if dbStore != nil {
		saveErr = dbStore.ReplaceSyncState(remoteFiles, metadata, *pageToken, ScopeFor(cfg))
	}
	if err := joinSyncErrors(moves.err(), limitErr, conflictErr, folderErr, tasksErr, saveErr); err != nil {
		return err
	}

	logger.Info("Sync cycle finished.")
	logger.Info("--------------------------------------------------")
	return nil
}

func duplicatePaths(remoteFiles types.DriveFileMap) pathSet {
	duplicates := make(pathSet)
	for path, file := range remoteFiles {
		if file.HasDuplicate {
			duplicates[path] = struct{}{}
		}
	}
	return duplicates
}

func trashesOneOfDuplicates(deletions []types.SyncTask, duplicates pathSet) bool {
	for _, deletion := range deletions {
		if deletion.Action == types.ActionDeleteRemote && duplicates.has(deletion.FilePath) {
			return true
		}
	}
	return false
}

func joinSyncErrors(moveErr, limitErr, conflictErr, folderErr, tasksErr, saveErr error) error {
	if tasksErr != nil {
		tasksErr = fmt.Errorf("sync tasks execution failed: %w", tasksErr)
	}
	if saveErr != nil {
		saveErr = fmt.Errorf("persist sync state: %w", saveErr)
	}
	return errors.Join(moveErr, limitErr, conflictErr, folderErr, tasksErr, saveErr)
}

func resolveTypeConflicts(
	ctx context.Context,
	driveService api.DriveClient,
	rootPath string,
	conflicts []typeConflict,
	localFiles types.LocalFileMap,
	remoteFiles types.DriveFileMap,
	metadata map[string]*types.FileMetadata,
	dryRun bool,
) error {
	var firstErr error
	for _, conflict := range conflicts {
		remote := remoteFiles[conflict.path]
		if remote == nil || localFiles[conflict.path] == nil {
			continue
		}
		var err error
		if conflict.remoteWins {
			err = replaceLocalWithRemote(rootPath, conflict.path, localFiles, metadata, dryRun)
		} else {
			err = replaceRemoteWithLocal(ctx, driveService, rootPath, conflict.path, remoteFiles, metadata, dryRun)
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("failed to reconcile path type change for %s: %w", conflict.path, err)
		}
	}
	return firstErr
}

func replaceLocalWithRemote(rootPath, path string, localFiles types.LocalFileMap, metadata map[string]*types.FileMetadata, dryRun bool) error {
	if dryRun {
		logger.Info("[DRY-RUN] TRASH_LOCAL_TYPE_CONFLICT", "path", path)
	} else {
		logger.Warn("Replacing local item with the new Drive item", "path", path)
		if err := utils.MoveToTrash(rootPath, filepath.Join(rootPath, path)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	delete(localFiles, path)
	for childPath := range localFiles {
		if isDescendant(childPath, path) {
			delete(localFiles, childPath)
		}
	}
	removeMetadata(metadata, path)
	return nil
}

func replaceRemoteWithLocal(ctx context.Context, driveService api.DriveClient, rootPath, path string, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata, dryRun bool) error {
	if dryRun {
		logger.Info("[DRY-RUN] TRASH_REMOTE_TYPE_CONFLICT", "path", path)
	} else {
		logger.Warn("Replacing Drive item with the local item", "path", path)
		if err := trashRemoteAndRecord(ctx, driveService, rootPath, path, remoteFiles[path]); err != nil {
			return err
		}
	}
	removeRemotePathAndMetadata(remoteFiles, metadata, path)
	return nil
}

func removeMetadata(metadata map[string]*types.FileMetadata, path string) {
	delete(metadata, path)
	for childPath := range metadata {
		if isDescendant(childPath, path) {
			delete(metadata, childPath)
		}
	}
}

func collapseLocalDeletionSubtrees(tasks []types.SyncTask, localFiles types.LocalFileMap) []types.SyncTask {
	deletedFolders := make([]string, 0)
	for _, task := range tasks {
		local := localFiles[task.FilePath]
		if task.Action == types.ActionDeleteLocal && local != nil && local.IsDirectory {
			deletedFolders = append(deletedFolders, task.FilePath)
		}
	}
	if len(deletedFolders) == 0 {
		return tasks
	}
	filtered := make([]types.SyncTask, 0, len(tasks))
	for _, task := range tasks {
		isDescendant := false
		for _, folder := range deletedFolders {
			if task.FilePath != folder && strings.HasPrefix(task.FilePath, folder+string(os.PathSeparator)) {
				isDescendant = true
				break
			}
		}
		if !isDescendant {
			filtered = append(filtered, task)
		}
	}
	return filtered
}

func collapseDeletionSubtrees(tasks []types.SyncTask, localFiles types.LocalFileMap, remoteFiles types.DriveFileMap) []types.SyncTask {
	tasks = collapseLocalDeletionSubtrees(tasks, localFiles)
	deletedRemoteFolders := make([]string, 0)
	for _, task := range tasks {
		if remote := remoteFiles[task.FilePath]; task.Action == types.ActionDeleteRemote && remote != nil && remote.IsDirectory {
			deletedRemoteFolders = append(deletedRemoteFolders, task.FilePath)
		}
	}
	filtered := make([]types.SyncTask, 0, len(tasks))
	for _, task := range tasks {
		descendant := false
		for _, folder := range deletedRemoteFolders {
			if task.Action == types.ActionDeleteRemote && task.FilePath != folder && isRemoteDescendant(task.FilePath, folder) {
				descendant = true
				break
			}
		}
		if !descendant {
			filtered = append(filtered, task)
		}
	}
	return filtered
}

func isRemoteDescendant(candidate, parent string) bool {
	candidate = strings.ReplaceAll(candidate, `\`, "/")
	parent = strings.TrimSuffix(strings.ReplaceAll(parent, `\`, "/"), "/")
	return strings.HasPrefix(candidate, parent+"/")
}

func cloneRemoteFiles(source types.DriveFileMap) types.DriveFileMap {
	clone := make(types.DriveFileMap, len(source))
	for path, file := range source {
		if file == nil {
			continue
		}
		copy := *file
		clone[path] = &copy
	}
	return clone
}

func cloneMetadata(source map[string]*types.FileMetadata) map[string]*types.FileMetadata {
	clone := make(map[string]*types.FileMetadata, len(source))
	for path, metadata := range source {
		if metadata == nil {
			continue
		}
		copy := *metadata
		clone[path] = &copy
	}
	return clone
}

type SyncOptions struct {
	DryRun             bool
	AllowUnsafeDeletes bool
	OnPlan             func(taskCount int)
	OnInventory        func(localItems, remoteItems int)
	OnTasks            func(tasks []types.SyncTask)
	OnTaskComplete     func(task types.SyncTask, err error)
}

// A delete with an identical copy on the other side is a move, not a loss.
func unpairedDeletions(tasks []types.SyncTask, localFiles types.LocalFileMap, remoteFiles types.DriveFileMap) []types.SyncTask {
	deletedLocal := make(map[string]struct{})
	deletedRemote := make(map[string]struct{})
	for _, task := range tasks {
		switch task.Action {
		case types.ActionDeleteLocal:
			deletedLocal[task.FilePath] = struct{}{}
		case types.ActionDeleteRemote:
			deletedRemote[task.FilePath] = struct{}{}
		}
	}

	localCopies := make(map[string]int)
	for path, local := range localFiles {
		_, deleting := deletedLocal[path]
		if local.IsDirectory || deleting || remoteFiles[path] != nil {
			continue
		}
		localCopies[local.MD5Checksum]++
	}
	remoteCopies := make(map[string]int)
	for path, remote := range remoteFiles {
		_, deleting := deletedRemote[path]
		if remote.IsDirectory || deleting || localFiles[path] != nil {
			continue
		}
		remoteCopies[remote.MD5Checksum]++
	}

	unpaired := make([]types.SyncTask, 0, len(tasks))
	for _, task := range tasks {
		switch task.Action {
		case types.ActionDeleteRemote:
			remote := remoteFiles[task.FilePath]
			if remote != nil && !remote.IsDirectory && takeCopy(localCopies, remote.MD5Checksum) {
				continue
			}
		case types.ActionDeleteLocal:
			local := localFiles[task.FilePath]
			if local != nil && !local.IsDirectory && takeCopy(remoteCopies, local.MD5Checksum) {
				continue
			}
		}
		unpaired = append(unpaired, task)
	}
	return unpaired
}

func takeCopy(copies map[string]int, checksum string) bool {
	if checksum == "" || copies[checksum] == 0 {
		return false
	}
	copies[checksum]--
	return true
}

func deletionLimitError(format string, values ...any) error {
	return fmt.Errorf(format+". Deletions are on hold. If they are intended, stop the service and run gdrive-bisync --allow-unsafe-deletes for one sync", values...)
}

func validateDeletionSafety(tasks []types.SyncTask, localFiles types.LocalFileMap, remoteFiles types.DriveFileMap, cfg *config.Config, allowUnsafe bool) error {
	if allowUnsafe {
		return nil
	}
	localFileCount, remoteFileCount := len(localFiles), len(remoteFiles)
	deletions, localDeletions, remoteDeletions := 0, 0, 0
	for _, task := range unpairedDeletions(withoutCountedFolders(tasks), localFiles, remoteFiles) {
		switch task.Action {
		case types.ActionDeleteLocal:
			deletions++
			localDeletions++
		case types.ActionDeleteRemote:
			deletions++
			remoteDeletions++
		}
	}
	if deletions == 0 {
		return nil
	}
	if cfg.MaxDeletionsPerSync > 0 && deletions > cfg.MaxDeletionsPerSync {
		return deletionLimitError("deletion safety threshold exceeded: planned %d deletions, maximum is %d", deletions, cfg.MaxDeletionsPerSync)
	}
	if cfg.MaxDeletionPercent > 0 {
		if localDeletions > 0 && localFileCount == 0 {
			return deletionLimitError("deletion safety threshold exceeded: %d local deletions with an empty local baseline", localDeletions)
		}
		if remoteDeletions > 0 && remoteFileCount == 0 {
			return deletionLimitError("deletion safety threshold exceeded: %d remote deletions with an empty remote baseline", remoteDeletions)
		}
		if localDeletions > 0 && float64(localDeletions)*100/float64(localFileCount) > cfg.MaxDeletionPercent {
			return deletionLimitError("local deletion safety threshold exceeded: %d of %d files", localDeletions, localFileCount)
		}
		if remoteDeletions > 0 && float64(remoteDeletions)*100/float64(remoteFileCount) > cfg.MaxDeletionPercent {
			return deletionLimitError("remote deletion safety threshold exceeded: %d of %d files", remoteDeletions, remoteFileCount)
		}
	}
	return nil
}

func removeRemotePathAndMetadata(
	remoteFiles types.DriveFileMap,
	metadata map[string]*types.FileMetadata,
	path string,
) []string {
	deletedMetadataPaths := make([]string, 0)
	remote, exists := remoteFiles[path]
	if !exists {
		return deletedMetadataPaths
	}

	delete(remoteFiles, path)
	if _, ok := metadata[path]; ok {
		delete(metadata, path)
		deletedMetadataPaths = append(deletedMetadataPaths, path)
	}

	if remote.IsDirectory {
		childPrefix := path + string(os.PathSeparator)
		for childPath := range remoteFiles {
			if strings.HasPrefix(childPath, childPrefix) {
				delete(remoteFiles, childPath)
			}
		}
		for childPath := range metadata {
			if strings.HasPrefix(childPath, childPrefix) {
				delete(metadata, childPath)
				deletedMetadataPaths = append(deletedMetadataPaths, childPath)
			}
		}
	}

	return deletedMetadataPaths
}

func determineTaskAction(
	filePath string,
	localFile *types.LocalFile,
	remoteFile *types.DriveFile,
	metadata map[string]*types.FileMetadata,
	createdRemoteFolders map[string]struct{},
) types.SyncAction {
	action := DetermineSyncAction(filePath, localFile, remoteFile, metadata)
	if action == types.ActionDeleteLocal && localFile != nil && remoteFile == nil && hasAncestorInSet(filePath, createdRemoteFolders) {
		return types.ActionUploadNew
	}
	return action
}

func hasAncestorInSet(path string, folders map[string]struct{}) bool {
	for parent := filepath.Dir(path); parent != "." && parent != string(os.PathSeparator); parent = filepath.Dir(parent) {
		if _, ok := folders[parent]; ok {
			return true
		}
	}
	return false
}

func shouldDeleteRemoteDirectory(
	path string,
	localFiles types.LocalFileMap,
	metadata map[string]*types.FileMetadata,
) bool {
	if _, ok := metadata[path]; ok {
		return true
	}

	childPrefix := path + string(os.PathSeparator)
	for localPath := range localFiles {
		if strings.HasPrefix(localPath, childPrefix) {
			return false
		}
	}
	for metadataPath := range metadata {
		if strings.HasPrefix(metadataPath, childPrefix) {
			return true
		}
	}

	return false
}
