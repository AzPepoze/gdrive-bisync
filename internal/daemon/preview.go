package daemon

import (
	"context"
	"os"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/core"
	"gdrive-bisync/internal/types"
	"gdrive-bisync/internal/utils"
)

// Plan counts what a sync would do.
type Plan struct {
	Uploads   int
	Downloads int
	Deletions int
	Folders   int
	Moves     int
}

func CountTasks(tasks []types.SyncTask) Plan {
	var plan Plan
	for _, task := range tasks {
		switch task.Action {
		case types.ActionUploadNew, types.ActionUploadUpdate, types.ActionUploadConflict:
			plan.Uploads++
		case types.ActionDownloadNew, types.ActionDownloadUpdate:
			plan.Downloads++
		case types.ActionDeleteLocal, types.ActionDeleteRemote:
			plan.Deletions++
		case types.ActionCreateLocalFolder:
			plan.Folders++
		case types.ActionMoveRemote, types.ActionMoveLocal:
			plan.Moves++
		}
	}
	return plan
}

// PreviewFirstSync plans the first sync of a pair of folders. It creates the local folder but changes no files.
func PreviewFirstSync(ctx context.Context, tokenFile string, cfg *config.Config) (Plan, error) {
	driveService, err := api.Connect(ctx, tokenFile)
	if err != nil {
		return Plan{}, err
	}
	if err := os.MkdirAll(utils.ResolvePath(cfg.LocalSyncPath), 0755); err != nil {
		return Plan{}, err
	}
	return previewFirstSync(ctx, driveService, cfg)
}

func previewFirstSync(ctx context.Context, driveService api.DriveClient, cfg *config.Config) (Plan, error) {
	var plan Plan
	var pageToken string
	err := core.Sync(ctx, driveService, types.DriveFileMap{}, map[string]*types.FileMetadata{}, cfg, &pageToken, nil, nil, core.SyncOptions{
		DryRun:  true,
		OnTasks: func(tasks []types.SyncTask) { plan = CountTasks(tasks) },
	})
	return plan, err
}
