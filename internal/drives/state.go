package drives

import (
	"errors"
	"os"
	"path/filepath"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/store"
	"gdrive-bisync/internal/utils"
)

// ForgetSyncState makes the next sync in this folder start fresh, which only adds and never deletes.
// Without it, saved state from another account or Drive folder would make missing files look deleted.
func ForgetSyncState(localPath string) error {
	database := filepath.Join(utils.ResolvePath(localPath), config.DefaultConfig.DBFileName)
	if _, err := store.BackupDatabase(database, config.DefaultConfig.DatabaseBackupCount); err != nil {
		return err
	}
	return removeIfPresent(database)
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
