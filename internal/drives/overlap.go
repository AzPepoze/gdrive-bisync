package drives

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"gdrive-bisync/internal/config"
	"gdrive-bisync/internal/utils"
)

// CheckLocalPath refuses a folder that shares files with another drive's folder,
// because two syncs in one folder read each other's work as deletions.
func (registry *Registry) CheckLocalPath(path, ownID string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("choose a folder on this computer")
	}
	folder := comparablePath(path)
	if filepath.Dir(folder) == folder {
		return fmt.Errorf("choose a folder, not a whole disk")
	}
	for _, drive := range registry.Drives {
		if drive.ID == ownID {
			continue
		}
		other, err := config.Load(registry.DrivePaths(drive.ID).ConfigFile)
		if err != nil {
			return fmt.Errorf("check the folder of drive %q: %w", drive.Name, err)
		}
		if pathsOverlap(folder, comparablePath(other.LocalSyncPath)) {
			return fmt.Errorf("%w: %q", ErrOverlap, drive.Name)
		}
	}
	return nil
}

func pathsOverlap(first, second string) bool {
	return first == second || contains(first, second) || contains(second, first)
}

func contains(folder, path string) bool {
	relative, err := filepath.Rel(folder, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func comparablePath(path string) string {
	resolved := resolveExistingPart(filepath.Clean(utils.ResolvePath(path)))
	if runtime.GOOS == "windows" {
		return strings.ToLower(resolved)
	}
	return resolved
}

// resolveExistingPart follows links in the part of the path that exists, because the folder itself may be new.
func resolveExistingPart(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolveExistingPart(parent), filepath.Base(path))
}
