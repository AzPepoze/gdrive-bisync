package core

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/types"
)

// Drive tells "Photos" and "photos" apart, but Windows does not. Without one spelling per path,
// a file saved under the other spelling looks deleted.

// ============================
// Types
// ============================

// casing maps a path in any spelling to the one spelling that a sync uses.
type casing struct {
	spelling map[string]string
}

var computerIgnoresCase = runtime.GOOS == "windows"

// ============================
// Helpers
// ============================

func foldCase(path string) string {
	return strings.ToLower(path)
}

func (casing *casing) of(path string) string {
	if known, exists := casing.spelling[foldCase(path)]; exists {
		return known
	}
	parent := filepath.Dir(path)
	if parent == "." || parent == path {
		return path
	}
	return filepath.Join(casing.of(parent), filepath.Base(path))
}

func (casing *casing) learn(path string) {
	key := foldCase(path)
	if _, known := casing.spelling[key]; !known {
		casing.spelling[key] = path
	}
}

// markCaseConflicts keeps one item per spelling group and holds back the others.
func markCaseConflicts(remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata, localFiles types.LocalFileMap) {
	groups := make(map[string][]string)
	for path := range remoteFiles {
		key := foldCase(path)
		groups[key] = append(groups[key], path)
	}
	for _, paths := range groups {
		kept := preferredSpelling(paths, metadata, localFiles)
		for _, path := range paths {
			file := remoteFiles[path]
			conflicts := path != kept
			if conflicts && !file.CaseConflict {
				logger.Warn("Another Drive item has the same name in other upper and lower case, so this one stays only on Drive", "path", path, "synced", kept)
			}
			file.CaseConflict = conflicts
		}
	}
}

// preferredSpelling stays with the item that was synced before, so the choice does not change between syncs.
func preferredSpelling(paths []string, metadata map[string]*types.FileMetadata, localFiles types.LocalFileMap) string {
	if len(paths) == 1 {
		return paths[0]
	}
	slices.Sort(paths)
	for _, path := range paths {
		if metadata[path] != nil && localFiles[path] != nil {
			return path
		}
	}
	for _, path := range paths {
		if metadata[path] != nil {
			return path
		}
	}
	for _, path := range paths {
		if localFiles[path] != nil {
			return path
		}
	}
	return paths[0]
}

func learnCasing(remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) *casing {
	casing := &casing{spelling: make(map[string]string, len(remoteFiles))}
	for _, path := range sortedKeys(remoteFiles) {
		if !hasCaseConflict(path, remoteFiles) {
			casing.learn(path)
		}
	}
	for _, path := range sortedKeys(metadata) {
		if isSyncRecord(metadata[path]) && !hasCaseConflict(path, remoteFiles) {
			casing.learn(path)
		}
	}
	return casing
}

// isSyncRecord is false for entries that only cache the hash of a local file.
func isSyncRecord(record *types.FileMetadata) bool {
	return hasBaseline(record) || record.LocalMD5Checksum == ""
}

func hasCaseConflict(path string, remoteFiles types.DriveFileMap) bool {
	for current := path; current != "."; current = filepath.Dir(current) {
		if remote := remoteFiles[current]; remote != nil && remote.CaseConflict {
			return true
		}
		if filepath.Dir(current) == current {
			return false
		}
	}
	return false
}

func respellLocalFiles(localFiles types.LocalFileMap, casing *casing) {
	for _, path := range sortedKeys(localFiles) {
		spelling := casing.of(path)
		if spelling == path {
			continue
		}
		file := localFiles[path]
		file.Path = spelling
		delete(localFiles, path)
		localFiles[spelling] = file
	}
}

// respellMetadata joins the record of the last sync with the one that the local scan made under another spelling.
func respellMetadata(metadata map[string]*types.FileMetadata, casing *casing, remoteFiles types.DriveFileMap) {
	for _, path := range sortedKeys(metadata) {
		spelling := casing.of(path)
		if spelling == path || hasCaseConflict(path, remoteFiles) {
			continue
		}
		moved := metadata[path]
		delete(metadata, path)
		metadata[spelling] = joinMetadata(metadata[spelling], moved)
	}
}

func joinMetadata(existing, moved *types.FileMetadata) *types.FileMetadata {
	if existing == nil {
		return moved
	}
	synced, scanned := existing, moved
	if !hasBaseline(existing) {
		synced, scanned = moved, existing
	}
	if hasBaseline(scanned) || scanned.LocalMD5Checksum == "" {
		return synced
	}
	return &types.FileMetadata{
		RemoteMD5Checksum: synced.RemoteMD5Checksum,
		LocalMD5Checksum:  scanned.LocalMD5Checksum,
		LocalModTime:      scanned.LocalModTime,
		LocalSize:         scanned.LocalSize,
	}
}

// ============================
// Main logic
// ============================

// useOneSpelling makes local files and saved records use the spelling on Drive.
func useOneSpelling(localFiles types.LocalFileMap, remoteFiles types.DriveFileMap, metadata map[string]*types.FileMetadata) {
	if !computerIgnoresCase {
		return
	}
	markCaseConflicts(remoteFiles, metadata, localFiles)
	casing := learnCasing(remoteFiles, metadata)
	respellLocalFiles(localFiles, casing)
	respellMetadata(metadata, casing, remoteFiles)
}

// isSpelledDifferently reports a local path that Drive knows only in other upper and lower case.
func isSpelledDifferently(path string, remoteFiles types.DriveFileMap) bool {
	if !computerIgnoresCase || remoteFiles[path] != nil {
		return false
	}
	for remotePath := range remoteFiles {
		if strings.EqualFold(remotePath, path) {
			return true
		}
	}
	return false
}
