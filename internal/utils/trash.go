package utils

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gdrive-bisync/internal/services/logger"

	"google.golang.org/api/googleapi"
)

// ============================
// Config
// ============================

const trashManifestName = "manifest.json"
const trashIDLayout = "20060102T150405.000000000"
const trashDayLayout = "02-01-2006"

const (
	TrashLocationLocal = "local"
	TrashLocationDrive = "drive"
)

var (
	ErrDriveTrashGone         = errors.New("no longer in Google Drive trash (emptied, or older than 30 days)")
	ErrGoogleLoginUnavailable = errors.New("not signed in to Google Drive")
)

// ============================
// Types
// ============================

type TrashEntry struct {
	ID           string    `json:"id"`
	OriginalPath string    `json:"originalPath"`
	TrashPath    string    `json:"trashPath"`
	DeletedAt    time.Time `json:"deletedAt"`
	IsDirectory  bool      `json:"isDirectory"`
	Location     string    `json:"location"`
	DriveFileID  string    `json:"driveFileId"`
	manifestPath string
}

type DriveUntrasher interface {
	UntrashRemoteFile(ctx context.Context, fileID string) error
}

type RestoreResult struct {
	Entry TrashEntry
	Err   error
}

// ============================
// Helpers
// ============================

func nextTrashEntryDirectory(rootAbsolute string, deletedAt time.Time) (string, error) {
	id := deletedAt.Format(trashIDLayout)
	dayDirectory := filepath.Join(rootAbsolute, ".trash", deletedAt.Format(trashDayLayout))
	entryDirectory := filepath.Join(dayDirectory, id)
	for suffix := 2; ; suffix++ {
		_, err := os.Stat(entryDirectory)
		if errors.Is(err, os.ErrNotExist) {
			return entryDirectory, nil
		}
		if err != nil {
			return "", err
		}
		entryDirectory = filepath.Join(dayDirectory, fmt.Sprintf("%s-%d", id, suffix))
	}
}

func relativeTrashPath(rootAbsolute string, filePath string, fileAbsolute string) (string, error) {
	relativePath, err := filepath.Rel(rootAbsolute, fileAbsolute)
	if err != nil || relativePath == "." || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %s is outside sync root %s", filePath, rootAbsolute)
	}
	if strings.HasPrefix(relativePath, ".trash"+string(filepath.Separator)) || relativePath == ".trash" {
		return "", fmt.Errorf("cannot trash a path already inside .trash")
	}
	return relativePath, nil
}

func writeTrashManifest(path string, entry TrashEntry) error {
	encoded, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		return fmt.Errorf("write trash manifest: %w", err)
	}
	return nil
}

func readTrashManifest(manifestPath string) (TrashEntry, error) {
	encoded, err := os.ReadFile(manifestPath)
	if err != nil {
		return TrashEntry{}, err
	}
	var entry TrashEntry
	if err := json.Unmarshal(encoded, &entry); err != nil {
		return TrashEntry{}, fmt.Errorf("parse %s: %w", manifestPath, err)
	}
	if entry.Location == "" {
		entry.Location = TrashLocationLocal
	}
	entry.manifestPath = manifestPath
	return entry, nil
}

func isDriveNotFound(err error) bool {
	var apiErr *googleapi.Error
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound
}

func untrashError(err error) error {
	if isDriveNotFound(err) {
		return ErrDriveTrashGone
	}
	return err
}

func removeTrashEntryFolder(rootPath string, entry TrashEntry) error {
	if entry.manifestPath == "" {
		return fmt.Errorf("trash entry %q has no manifest path", entry.ID)
	}
	folder := filepath.Dir(entry.manifestPath)
	if !pathWithin(filepath.Join(rootPath, ".trash"), folder) {
		return fmt.Errorf("trash entry %q is outside the trash folder", entry.ID)
	}
	return os.RemoveAll(folder)
}

func trashEntryMatches(originalPath string, pattern string) bool {
	for _, candidate := range pathAndParents(filepath.ToSlash(originalPath)) {
		if matched, _ := path.Match(pattern, candidate); matched {
			return true
		}
	}
	return false
}

func pathAndParents(slashPath string) []string {
	candidates := make([]string, 0)
	for current := slashPath; current != "." && current != "/" && current != ""; current = path.Dir(current) {
		candidates = append(candidates, current)
	}
	return candidates
}

func restoreEntry(ctx context.Context, rootPath string, entry TrashEntry, drive DriveUntrasher) error {
	if entry.Location == TrashLocationDrive {
		return restoreDriveEntry(ctx, rootPath, entry, drive)
	}
	_, err := RestoreTrash(rootPath, entry.ID)
	return err
}

func restoreDriveEntry(ctx context.Context, rootPath string, entry TrashEntry, drive DriveUntrasher) error {
	if drive == nil {
		return ErrGoogleLoginUnavailable
	}
	if err := drive.UntrashRemoteFile(ctx, entry.DriveFileID); err != nil {
		return untrashError(err)
	}
	return removeTrashEntryFolder(rootPath, entry)
}

// ============================
// Local trash
// ============================

func MoveToTrash(rootPath string, filePath string) error {
	_, err := TrashPath(rootPath, filePath)
	return err
}

func TrashPath(rootPath string, filePath string) (TrashEntry, error) {
	rootAbsolute, err := filepath.Abs(rootPath)
	if err != nil {
		return TrashEntry{}, err
	}
	fileAbsolute, err := filepath.Abs(filePath)
	if err != nil {
		return TrashEntry{}, err
	}
	relativePath, err := relativeTrashPath(rootAbsolute, filePath, fileAbsolute)
	if err != nil {
		return TrashEntry{}, err
	}

	info, err := os.Stat(fileAbsolute)
	if err != nil {
		return TrashEntry{}, err
	}

	deletedAt := time.Now()
	entryDirectory, err := nextTrashEntryDirectory(rootAbsolute, deletedAt)
	if err != nil {
		return TrashEntry{}, err
	}

	trashPath := filepath.Join(entryDirectory, "files", relativePath)
	if err := os.MkdirAll(filepath.Dir(trashPath), 0700); err != nil {
		return TrashEntry{}, fmt.Errorf("create trash directory: %w", err)
	}
	if err := os.Rename(fileAbsolute, trashPath); err != nil {
		return TrashEntry{}, fmt.Errorf("move to trash: %w", err)
	}

	entry := TrashEntry{
		ID:           filepath.Base(entryDirectory),
		OriginalPath: filepath.ToSlash(relativePath),
		TrashPath:    trashPath,
		DeletedAt:    deletedAt,
		IsDirectory:  info.IsDir(),
		Location:     TrashLocationLocal,
	}
	if err := writeTrashManifest(filepath.Join(entryDirectory, trashManifestName), entry); err != nil {
		_ = os.Rename(trashPath, fileAbsolute)
		return TrashEntry{}, err
	}
	return entry, nil
}

func RestoreTrash(rootPath string, entryID string) (TrashEntry, error) {
	entries, err := ListTrash(rootPath)
	if err != nil {
		return TrashEntry{}, err
	}
	var selected *TrashEntry
	for index := range entries {
		if entries[index].ID == entryID {
			if selected != nil {
				return TrashEntry{}, fmt.Errorf("trash ID %q is ambiguous", entryID)
			}
			selected = &entries[index]
		}
	}
	if selected == nil {
		return TrashEntry{}, fmt.Errorf("trash entry %q not found", entryID)
	}

	rootAbsolute, err := filepath.Abs(rootPath)
	if err != nil {
		return TrashEntry{}, err
	}
	destination := filepath.Join(rootAbsolute, filepath.FromSlash(selected.OriginalPath))
	if !pathWithinWithoutSymlinks(rootAbsolute, filepath.Dir(destination)) {
		return TrashEntry{}, fmt.Errorf("trash entry contains unsafe original path %q", selected.OriginalPath)
	}
	trashRoot := filepath.Join(rootAbsolute, ".trash")
	if !pathWithinWithoutSymlinks(trashRoot, selected.TrashPath) {
		return TrashEntry{}, fmt.Errorf("trash entry contains unsafe payload path")
	}
	if _, err := os.Stat(destination); err == nil {
		return TrashEntry{}, fmt.Errorf("refusing to overwrite existing path %s", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return TrashEntry{}, err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return TrashEntry{}, err
	}
	if err := os.Rename(selected.TrashPath, destination); err != nil {
		return TrashEntry{}, fmt.Errorf("restore trash entry: %w", err)
	}
	if err := os.Remove(selected.manifestPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return TrashEntry{}, err
	}
	return *selected, nil
}

// ============================
// Drive trash
// ============================

func RecordDriveTrash(rootPath string, originalPath string, driveFileID string, isDirectory bool, deletedAt time.Time) (TrashEntry, error) {
	rootAbsolute, err := filepath.Abs(rootPath)
	if err != nil {
		return TrashEntry{}, err
	}
	entryDirectory, err := nextTrashEntryDirectory(rootAbsolute, deletedAt)
	if err != nil {
		return TrashEntry{}, err
	}
	if err := os.MkdirAll(entryDirectory, 0700); err != nil {
		return TrashEntry{}, fmt.Errorf("create trash directory: %w", err)
	}

	entry := TrashEntry{
		ID:           filepath.Base(entryDirectory),
		OriginalPath: filepath.ToSlash(originalPath),
		DeletedAt:    deletedAt,
		IsDirectory:  isDirectory,
		Location:     TrashLocationDrive,
		DriveFileID:  driveFileID,
	}
	if err := writeTrashManifest(filepath.Join(entryDirectory, trashManifestName), entry); err != nil {
		return TrashEntry{}, err
	}
	return entry, nil
}

func RestoreEntries(ctx context.Context, rootPath string, entries []TrashEntry, drive DriveUntrasher) []RestoreResult {
	results := make([]RestoreResult, 0, len(entries))
	for _, entry := range entries {
		results = append(results, RestoreResult{Entry: entry, Err: restoreEntry(ctx, rootPath, entry, drive)})
	}
	return results
}

// ============================
// Listing and matching
// ============================

func ListTrash(rootPath string) ([]TrashEntry, error) {
	manifestPaths, err := filepath.Glob(filepath.Join(rootPath, ".trash", "*", "*", trashManifestName))
	if err != nil {
		return nil, err
	}
	entries := make([]TrashEntry, 0, len(manifestPaths))
	for _, manifestPath := range manifestPaths {
		entry, err := readTrashManifest(manifestPath)
		if err != nil {
			logger.Warn("Skipping unreadable trash entry", "error", err)
			continue
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].DeletedAt.After(entries[j].DeletedAt) })
	return entries, nil
}

func MatchTrash(entries []TrashEntry, pattern string) []TrashEntry {
	matched := make([]TrashEntry, 0)
	for _, entry := range entries {
		if trashEntryMatches(entry.OriginalPath, pattern) {
			matched = append(matched, entry)
		}
	}
	return matched
}

func pathWithinWithoutSymlinks(root, candidate string) bool {
	if !pathWithin(root, candidate) {
		return false
	}
	rootAbsolute, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	candidateAbsolute, err := filepath.Abs(candidate)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(rootAbsolute, candidateAbsolute)
	if err != nil {
		return false
	}
	current := rootAbsolute
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		if component == "" || component == "." {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func pathWithin(root string, candidate string) bool {
	rootAbsolute, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	candidateAbsolute, err := filepath.Abs(candidate)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(rootAbsolute, candidateAbsolute)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
