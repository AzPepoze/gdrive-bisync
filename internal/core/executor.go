package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/services/scanner"
	"gdrive-bisync/internal/types"
	"gdrive-bisync/internal/utils"
)

const transferAttempts = 3

var transferRetryDelay = 10 * time.Second

type Executor struct {
	driveService   api.DriveClient
	remoteFiles    types.DriveFileMap
	metadata       map[string]*types.FileMetadata
	cfg            *config.Config
	metaMu         sync.Mutex
	localPath      string
	sharedState    *SharedState
	dryRun         bool
	onTaskComplete func(task types.SyncTask, err error)
}

func (executor *Executor) SetTaskCompleteCallback(callback func(task types.SyncTask, err error)) {
	executor.onTaskComplete = callback
}

func NewExecutor(
	driveService api.DriveClient,
	remoteFiles types.DriveFileMap,
	metadata map[string]*types.FileMetadata,
	cfg *config.Config,
	localPath string,
	sharedState *SharedState,
	dryRun bool,
) *Executor {
	return &Executor{
		driveService: driveService,
		remoteFiles:  remoteFiles,
		metadata:     metadata,
		cfg:          cfg,
		localPath:    localPath,
		sharedState:  sharedState,
		dryRun:       dryRun,
	}
}

func (executor *Executor) ExecuteTasks(tasks []types.SyncTask) error {
	if len(tasks) == 0 {
		logger.Info("All files are up to date.")
		return nil
	}

	logger.Info(fmt.Sprintf("Executing %d sync tasks...", len(tasks)))
	if executor.dryRun {
		for index, task := range tasks {
			logger.Info(fmt.Sprintf("[DRY-RUN %d/%d] %s: %s", index+1, len(tasks), task.Action.String(), task.FilePath))
		}
		return nil
	}

	ctx, abort := context.WithCancel(context.Background())
	defer abort()
	var group errgroup.Group
	failures := &taskFailures{}
	finish := func(task types.SyncTask, err error) {
		if errors.Is(err, context.Canceled) && ctx.Err() != nil {
			failures.countSkipped()
			return
		}
		failures.add(err)
		executor.reportTaskComplete(task, err)
		if api.IsConnectionError(err) {
			abort()
		}
	}
	downloadSlots := make(chan struct{}, executor.cfg.MaxConcurrentDownloads)
	uploadSlots := make(chan struct{}, executor.cfg.MaxConcurrentUploads)
	deletionTasks := make([]struct {
		task  types.SyncTask
		index int
	}, 0)

	for index, task := range tasks {
		taskCopy := task
		taskIndex := index + 1

		switch task.Action {
		case types.ActionDownloadNew, types.ActionDownloadUpdate:
			group.Go(func() error {
				if err := acquireTransferSlot(ctx, downloadSlots); err != nil {
					finish(taskCopy, err)
					return nil
				}
				defer func() { <-downloadSlots }()
				finish(taskCopy, executor.downloadWithRetry(ctx, taskCopy, taskIndex, len(tasks)))
				return nil
			})

		case types.ActionUploadNew, types.ActionUploadUpdate, types.ActionUploadConflict:
			group.Go(func() error {
				if err := acquireTransferSlot(ctx, uploadSlots); err != nil {
					finish(taskCopy, err)
					return nil
				}
				defer func() { <-uploadSlots }()
				finish(taskCopy, executor.uploadWithRetry(ctx, taskCopy, taskIndex, len(tasks)))
				return nil
			})

		case types.ActionDeleteLocal:
			deletionTasks = append(deletionTasks, struct {
				task  types.SyncTask
				index int
			}{taskCopy, taskIndex})

		case types.ActionDeleteRemote:
			deletionTasks = append(deletionTasks, struct {
				task  types.SyncTask
				index int
			}{taskCopy, taskIndex})

		case types.ActionCreateLocalFolder:
			group.Go(func() error {
				finish(taskCopy, executor.createLocalFolder(taskCopy, taskIndex, len(tasks)))
				return nil
			})
		}
	}

	_ = group.Wait()
	if err := failures.summary(len(tasks)); err != nil {
		if len(deletionTasks) > 0 {
			logger.Warn("Some transfers failed, deletions wait for the next sync", "deletions", len(deletionTasks))
		}
		return err
	}
	for _, deletion := range deletionTasks {
		finish(deletion.task, executor.deleteItem(deletion.task, deletion.index, len(tasks)))
		if ctx.Err() != nil {
			break
		}
	}
	return failures.summary(len(tasks))
}

func (executor *Executor) deleteItem(task types.SyncTask, index, total int) error {
	if task.Action == types.ActionDeleteLocal {
		return executor.handleDeleteLocal(task, index, total)
	}
	return executor.handleDeleteRemote(task, index, total)
}

type taskFailures struct {
	mu      sync.Mutex
	first   error
	failed  int
	skipped int
}

func (failures *taskFailures) add(err error) {
	if err == nil {
		return
	}
	failures.mu.Lock()
	defer failures.mu.Unlock()
	failures.failed++
	if failures.first == nil {
		failures.first = err
	}
}

func (failures *taskFailures) countSkipped() {
	failures.mu.Lock()
	defer failures.mu.Unlock()
	failures.skipped++
}

func (failures *taskFailures) summary(total int) error {
	failures.mu.Lock()
	defer failures.mu.Unlock()
	if failures.first == nil {
		return nil
	}
	return fmt.Errorf("%d of %d tasks failed, %d skipped, first error: %w", failures.failed, total, failures.skipped, failures.first)
}

func (executor *Executor) reportTaskComplete(task types.SyncTask, err error) {
	if executor.onTaskComplete != nil {
		executor.onTaskComplete(task, err)
	}
}

func (executor *Executor) createLocalFolder(task types.SyncTask, index, total int) error {
	logger.Info(fmt.Sprintf("[%d/%d] %s: %s", index, total, task.Action.String(), task.FilePath))
	localFolderPath, err := localPathWithinRoot(executor.localPath, task.FilePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(localFolderPath, 0755); err != nil {
		return fmt.Errorf("create local folder %s: %w", task.FilePath, err)
	}
	executor.metaMu.Lock()
	executor.metadata[task.FilePath] = &types.FileMetadata{}
	executor.metaMu.Unlock()
	return nil
}

func acquireTransferSlot(ctx context.Context, slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (executor *Executor) downloadWithRetry(ctx context.Context, task types.SyncTask, index, total int) error {
	localFilePath, err := localPathWithinRoot(executor.localPath, task.FilePath)
	if err != nil {
		return err
	}
	executor.metaMu.Lock()
	remoteFile := executor.remoteFiles[task.FilePath]
	executor.metaMu.Unlock()

	if executor.sharedState != nil {
		executor.sharedState.AddActiveDownload(task.FilePath)
		defer executor.sharedState.RemoveActiveDownload(task.FilePath)
	}

	logger.Info(fmt.Sprintf("[%d/%d] %s: %s", index, total, task.Action.String(), task.FilePath))

	if remoteFile == nil || remoteFile.ID == "" {
		return fmt.Errorf("cannot download %s: remote ID missing", task.FilePath)
	}

	if err := os.MkdirAll(filepath.Dir(localFilePath), 0755); err != nil {
		logger.Error("Failed to create dir", "path", filepath.Dir(localFilePath), "error", err)
		return err
	}

	var lastErr error
	for attempt := 1; attempt <= transferAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		logger.Info("Downloading file from Google Drive", "path", task.FilePath, "attempt", attempt)
		err := executor.driveService.DownloadFile(ctx, api.DownloadFileRequest{
			FileID:          remoteFile.ID,
			DestinationPath: localFilePath,
			BeforeReplace: func() error {
				return executor.preserveLocalEdit(task.FilePath, localFilePath, remoteFile.MD5Checksum)
			},
		})
		if err == nil {
			executor.metaMu.Lock()
			recordDownloadedFile(executor.metadata, task.FilePath, localFilePath, remoteFile.MD5Checksum)
			executor.metaMu.Unlock()
			return nil
		}

		lastErr = err
		logger.Error("Failed to download file", "path", task.FilePath, "error", err, "attempt", attempt)
		if api.IsPermanentError(err) {
			return fmt.Errorf("failed to download %s: %w", task.FilePath, err)
		}
		if attempt < transferAttempts {
			if err := waitForRetry(ctx, transferRetryDelay); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("failed to download %s after %d attempts: %w", task.FilePath, transferAttempts, lastErr)
}

// preserveLocalEdit moves a local file to trash when a download would replace content that was never synced.
func (executor *Executor) preserveLocalEdit(path, localFilePath, downloadedMD5 string) error {
	currentMD5, err := scanner.GetFileMD5(localFilePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check local file before replacing it: %w", err)
	}

	executor.metaMu.Lock()
	lastSynced := executor.metadata[path]
	isSyncedContent := hasBaseline(lastSynced) && lastSynced.RemoteMD5Checksum == currentMD5
	executor.metaMu.Unlock()
	if isSyncedContent || currentMD5 == downloadedMD5 {
		return nil
	}

	logger.Warn("Local file has changes that were never uploaded, keeping a copy in trash", "path", path)
	return utils.MoveToTrash(executor.localPath, localFilePath)
}

func (executor *Executor) uploadWithRetry(ctx context.Context, task types.SyncTask, index, total int) error {
	logger.Info(fmt.Sprintf("[%d/%d] %s: %s", index, total, task.Action.String(), task.FilePath))
	localFilePath, err := localPathWithinRoot(executor.localPath, task.FilePath)
	if err != nil {
		return err
	}
	executor.metaMu.Lock()
	remoteFile := executor.remoteFiles[task.FilePath]
	parentFolderID, ok := resolveRemoteParentFolderID(task.FilePath, executor.remoteFiles, executor.cfg.RemoteFolderID)
	executor.metaMu.Unlock()
	if !ok {
		return fmt.Errorf("cannot upload %s: remote parent folder is unavailable", task.FilePath)
	}

	request := api.UploadFileRequest{
		LocalPath:  localFilePath,
		RemotePath: task.FilePath,
		Name:       filepath.Base(task.FilePath),
		FolderID:   parentFolderID,
	}
	if remoteFile != nil {
		request.FileID = remoteFile.ID
	}

	var lastErr error
	for attempt := 1; attempt <= transferAttempts; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		logger.Info("Uploading file to Google Drive", "path", task.FilePath, "attempt", attempt)
		uploadedFile, uploadedFrom, err := uploadLocalFile(ctx, executor.driveService, request)
		if err == nil {
			executor.metaMu.Lock()
			uploadedFile.HasDuplicate = remoteFile != nil && remoteFile.HasDuplicate
			executor.remoteFiles[task.FilePath] = uploadedFile
			recordUploadedFile(executor.metadata, task.FilePath, uploadedFrom, uploadedFile.MD5Checksum)
			executor.metaMu.Unlock()
			return nil
		}

		lastErr = err
		if errors.Is(err, os.ErrNotExist) {
			logger.Info("File disappeared before its upload, the next sync handles it", "path", task.FilePath)
			return nil
		}
		logger.Error("Failed to upload file", "path", task.FilePath, "error", err, "attempt", attempt)
		if api.IsPermanentError(err) {
			return fmt.Errorf("failed to upload %s: %w", task.FilePath, err)
		}
		if attempt < transferAttempts {
			if err := waitForRetry(ctx, transferRetryDelay); err != nil {
				return err
			}
		}
	}
	return fmt.Errorf("failed to upload %s after %d attempts: %w", task.FilePath, transferAttempts, lastErr)
}

func (executor *Executor) handleDeleteLocal(task types.SyncTask, index, total int) error {
	logger.Info(fmt.Sprintf("[%d/%d] %s: %s", index, total, task.Action.String(), task.FilePath))
	localFilePath := filepath.Join(executor.localPath, task.FilePath)

	// Move to trash instead of permanently deleting
	// This is only triggered when the remote file was deleted (not updated)
	if err := utils.MoveToTrash(executor.localPath, localFilePath); err != nil {
		if !os.IsNotExist(err) {
			logger.Error("Failed to move local file to trash", "path", task.FilePath, "error", err)
			return fmt.Errorf("trash local file %s: %w", task.FilePath, err)
		}
	}

	executor.metaMu.Lock()
	removeMetadata(executor.metadata, task.FilePath)
	executor.metaMu.Unlock()
	return nil
}

func (executor *Executor) handleDeleteRemote(task types.SyncTask, index, total int) error {
	logger.Info(fmt.Sprintf("[%d/%d] %s: %s", index, total, task.Action.String(), task.FilePath))
	executor.metaMu.Lock()
	remoteFile := executor.remoteFiles[task.FilePath]
	executor.metaMu.Unlock()

	if remoteFile != nil && remoteFile.ID != "" {
		if err := trashRemoteAndRecord(context.Background(), executor.driveService, executor.localPath, task.FilePath, remoteFile); err != nil {
			logger.Error("Failed to trash remote file", "path", task.FilePath, "error", err)
			return fmt.Errorf("trash remote file %s: %w", task.FilePath, err)
		}

		executor.metaMu.Lock()
		delete(executor.metadata, task.FilePath)
		delete(executor.remoteFiles, task.FilePath)

		if remoteFile.IsDirectory {
			for key := range executor.remoteFiles {
				if isRemoteDescendant(key, task.FilePath) {
					delete(executor.remoteFiles, key)
					delete(executor.metadata, key)
				}
			}
		}
		executor.metaMu.Unlock()
	} else {
		return fmt.Errorf("cannot trash remote file %s: remote ID missing", task.FilePath)
	}
	return nil
}

// uploadLocalFile also returns the file info from before the upload. If the file changes
// during the upload, that info no longer matches and the next scan hashes it again.
func uploadLocalFile(ctx context.Context, driveService api.DriveClient, request api.UploadFileRequest) (*types.DriveFile, os.FileInfo, error) {
	info, err := os.Stat(request.LocalPath)
	if err != nil {
		return nil, nil, err
	}
	uploadedFile, err := driveService.UploadOrUpdateFile(ctx, request)
	return uploadedFile, info, err
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func localPathWithinRoot(root, relativePath string) (string, error) {
	if filepath.IsAbs(relativePath) {
		return "", fmt.Errorf("unsafe absolute sync path %q", relativePath)
	}
	cleaned := filepath.Clean(relativePath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe sync path %q", relativePath)
	}
	return filepath.Join(root, cleaned), nil
}
