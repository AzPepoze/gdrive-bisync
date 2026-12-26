package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"gdrive-bisync/internal/services/logger"
)

var (
	DefaultConfig = Config{
		LocalSyncPath:          "~/GoogleDrive",
		RemoteFolderID:         "root",
		DBFileName:             ".gdrive-bisync.db",
		MetadataFileName:       ".gdrive-bisync-metadata.json",
		StateFileName:          ".gdrive-bisync-state.json",
		WatchDebounceDelay:     5000,
		PeriodicSyncIntervalMs: 1 * 60 * 1000,
		MaxConcurrentScans:     20,
		MaxConcurrentDownloads: 20,
		MaxConcurrentUploads:   10,
		MaxRetries:             10,
		MaxDeletionsPerSync:    20,
		MaxDeletionPercent:     5,
		DatabaseBackupCount:    5,
		DesktopNotifications:   true,
		NotificationCooldownMs: 30 * 60 * 1000,
		ShowLogs:               false,
		Ignore:                 defaultIgnore,
	}
)

// defaultIgnore lists dependency folders and tool caches that are rebuilt locally.
var defaultIgnore = []string{
	`(^|.*[\\/])node_modules([\\/].*|$)`,
	`(^|.*[\\/])\.venv([\\/].*|$)`,
	`(^|.*[\\/])__pycache__([\\/].*|$)`,
	`(^|.*[\\/])\.pytest_cache([\\/].*|$)`,
	`(^|.*[\\/])\.mypy_cache([\\/].*|$)`,
	`(^|.*[\\/])\.ruff_cache([\\/].*|$)`,
	`(^|.*[\\/])\.cache([\\/].*|$)`,
	`(^|.*[\\/])\.gradle([\\/].*|$)`,
	`(^|.*[\\/])\.next([\\/].*|$)`,
	`(^|.*[\\/])\.parcel-cache([\\/].*|$)`,
}

type Config struct {
	Ignore                 []string `json:"ignore"`
	LocalSyncPath          string   `json:"LOCAL_SYNC_PATH"`
	RemoteFolderID         string   `json:"REMOTE_FOLDER_ID"`
	DBFileName             string   `json:"DB_FILE_NAME"`
	MetadataFileName       string   `json:"METADATA_FILE_NAME"`
	StateFileName          string   `json:"STATE_FILE_NAME"`
	WatchDebounceDelay     int      `json:"WATCH_DEBOUNCE_DELAY"`
	PeriodicSyncIntervalMs int      `json:"PERIODIC_SYNC_INTERVAL_MS"`
	MaxConcurrentScans     int      `json:"MAX_CONCURRENT_SCANS"`
	MaxConcurrentDownloads int      `json:"MAX_CONCURRENT_DOWNLOADS"`
	MaxConcurrentUploads   int      `json:"MAX_CONCURRENT_UPLOADS"`
	MaxRetries             int      `json:"MAX_RETRIES"`
	MaxDeletionsPerSync    int      `json:"MAX_DELETIONS_PER_SYNC"`
	MaxDeletionPercent     float64  `json:"MAX_DELETION_PERCENT"`
	DatabaseBackupCount    int      `json:"DATABASE_BACKUP_COUNT"`
	DesktopNotifications   bool     `json:"DESKTOP_NOTIFICATIONS"`
	NotificationCooldownMs int      `json:"NOTIFICATION_COOLDOWN_MS"`
	ShowLogs               bool     `json:"SHOW_LOGS"`
	IgnoreRegexps          []*regexp.Regexp
}

// Load reads the settings file. A missing file means default settings.
func Load(path string) (*Config, error) {
	config := DefaultConfig
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		logger.Warn("Config file not found. Using default settings.", "path", path)
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", path, err)
	default:
		if err := json.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
	}
	return finish(config)
}

// WithFolders returns a copy of the settings for another pair of folders.
func (config Config) WithFolders(localPath, remoteFolderID string) *Config {
	config.LocalSyncPath = localPath
	config.RemoteFolderID = remoteFolderID
	return &config
}

// NewForFolders returns default settings for a pair of folders.
func NewForFolders(localPath, remoteFolderID string) (*Config, error) {
	return finish(*DefaultConfig.WithFolders(localPath, remoteFolderID))
}

func finish(config Config) (*Config, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	config.Ignore = append(slices.Clone(config.Ignore), config.ownFilePatterns()...)
	config.IgnoreRegexps = compilePatterns(config.Ignore)
	return &config, nil
}

// ownFilePatterns match the files that this program keeps inside the synced folder.
func (config Config) ownFilePatterns() []string {
	patterns := make([]string, 0, 6)
	for _, name := range []string{config.DBFileName, config.MetadataFileName, config.StateFileName} {
		if name != "" {
			patterns = append(patterns, "^"+regexp.QuoteMeta(name)+"$")
		}
	}
	return append(patterns,
		`(^|.*[\\/])\.trash([\\/].*|$)`,
		`(^|.*[\\/])\.gdrive-bisync-backups([\\/].*|$)`,
		`(^|.*[\\/])\.gdrive-download-.*\.partial$`,
	)
}

// OwnIgnore returns the user's patterns, without the ones that finish adds.
func (config Config) OwnIgnore() []string {
	return slices.Clone(config.Ignore[:len(config.Ignore)-len(config.ownFilePatterns())])
}

func compilePatterns(patterns []string) []*regexp.Regexp {
	compiled := make([]*regexp.Regexp, 0, len(patterns))
	for _, pattern := range patterns {
		expression, err := regexp.Compile(pattern)
		if err != nil {
			logger.Warn("Invalid ignore pattern", "pattern", pattern, "error", err)
			continue
		}
		compiled = append(compiled, expression)
	}
	return compiled
}
func (config Config) Validate() error {
	if config.WatchDebounceDelay < 0 {
		return fmt.Errorf("WATCH_DEBOUNCE_DELAY must not be negative")
	}
	if config.PeriodicSyncIntervalMs <= 0 {
		return fmt.Errorf("PERIODIC_SYNC_INTERVAL_MS must be greater than zero")
	}
	if config.MaxConcurrentScans <= 0 || config.MaxConcurrentDownloads <= 0 || config.MaxConcurrentUploads <= 0 {
		return fmt.Errorf("concurrency limits must be greater than zero")
	}
	if config.MaxRetries <= 0 {
		return fmt.Errorf("MAX_RETRIES must be greater than zero")
	}
	if config.MaxDeletionsPerSync < 0 || config.MaxDeletionPercent < 0 || config.MaxDeletionPercent > 100 {
		return fmt.Errorf("deletion thresholds must be non-negative and percentage must not exceed 100")
	}
	if config.DatabaseBackupCount < 0 {
		return fmt.Errorf("DATABASE_BACKUP_COUNT must not be negative")
	}
	if config.NotificationCooldownMs < 0 {
		return fmt.Errorf("NOTIFICATION_COOLDOWN_MS must not be negative")
	}
	return nil
}
