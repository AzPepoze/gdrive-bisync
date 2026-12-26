package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"gdrive-bisync/internal/utils"
)

// ============================
// Config
// ============================

const (
	KeyIgnore                 = "ignore"
	KeyLocalSyncPath          = "LOCAL_SYNC_PATH"
	KeyRemoteFolderID         = "REMOTE_FOLDER_ID"
	KeyPeriodicSyncIntervalMs = "PERIODIC_SYNC_INTERVAL_MS"
	KeyMaxDeletionsPerSync    = "MAX_DELETIONS_PER_SYNC"
	KeyMaxDeletionPercent     = "MAX_DELETION_PERCENT"
	KeyDesktopNotifications   = "DESKTOP_NOTIFICATIONS"

	settingsFileMode os.FileMode = 0600
)

// ============================
// Main logic
// ============================

// Update changes only the given keys in the settings file and keeps everything else in it.
// Settings that would not load are refused and the file stays as it was.
func Update(path string, changes map[string]any) error {
	settings, err := readSettings(path)
	if err != nil {
		return err
	}
	for key, value := range changes {
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("save %s: %w", key, err)
		}
		settings[key] = encoded
	}
	content, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := checkSettings(content); err != nil {
		return err
	}
	return utils.WriteFileAtomic(path, append(content, '\n'), settingsFileMode)
}

func readSettings(path string) (map[string]json.RawMessage, error) {
	settings := make(map[string]json.RawMessage)
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(content, &settings); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return settings, nil
}

func checkSettings(content []byte) error {
	config := DefaultConfig
	if err := json.Unmarshal(content, &config); err != nil {
		return err
	}
	return config.Validate()
}
