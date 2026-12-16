package main

import (
	"context"
	"fmt"
	"time"

	"gdrive-bisync/internal/api"
	"gdrive-bisync/internal/appstate"
	"gdrive-bisync/internal/services/logger"
	"gdrive-bisync/internal/utils"
)

// ============================
// Types
// ============================

type trashRequest struct {
	list    bool
	ids     []string
	pattern string
}

// ============================
// Helpers
// ============================

func (request trashRequest) isTrashCommand() bool {
	return request.list || len(request.ids) > 0 || request.pattern != ""
}

func findTrashEntry(entries []utils.TrashEntry, id string) (utils.TrashEntry, bool) {
	for _, entry := range entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return utils.TrashEntry{}, false
}

func selectTrashByIDs(entries []utils.TrashEntry, ids []string) (selected []utils.TrashEntry, missing []string) {
	for _, id := range ids {
		entry, found := findTrashEntry(entries, id)
		if !found {
			missing = append(missing, id)
			continue
		}
		selected = append(selected, entry)
	}
	return selected, missing
}

func uniqueTrashEntries(entries []utils.TrashEntry) []utils.TrashEntry {
	seen := make(map[string]bool)
	unique := make([]utils.TrashEntry, 0, len(entries))
	for _, entry := range entries {
		if seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		unique = append(unique, entry)
	}
	return unique
}

func hasDriveEntry(entries []utils.TrashEntry) bool {
	for _, entry := range entries {
		if entry.Location == utils.TrashLocationDrive {
			return true
		}
	}
	return false
}

func driveUntrasherFor(ctx context.Context, entries []utils.TrashEntry) utils.DriveUntrasher {
	if !hasDriveEntry(entries) {
		return nil
	}
	httpClient, err := api.Authorize(ctx)
	if err != nil {
		logger.Error("Google Drive login failed", "error", err)
		return nil
	}
	service, err := api.NewDriveService(httpClient)
	if err != nil {
		logger.Error("Failed to create Drive service", "error", err)
		return nil
	}
	return service
}

func countRestored(results []utils.RestoreResult) int {
	restored := 0
	for _, result := range results {
		if result.Err == nil {
			restored++
		}
	}
	return restored
}

func restoredDriveEntry(results []utils.RestoreResult) bool {
	for _, result := range results {
		if result.Err == nil && result.Entry.Location == utils.TrashLocationDrive {
			return true
		}
	}
	return false
}

func printRestoreResults(results []utils.RestoreResult) {
	for _, result := range results {
		if result.Err != nil {
			fmt.Printf("failed    %s: %v\n", result.Entry.OriginalPath, result.Err)
			continue
		}
		fmt.Printf("restored  %s\n", result.Entry.OriginalPath)
	}
}

func printMissingTrash(missing []string) {
	for _, id := range missing {
		fmt.Printf("failed: %s: not found\n", id)
	}
}

func requestSyncAfterDriveRestore(paths appstate.Paths) {
	if err := appstate.Request(paths.SyncNowFile); err != nil {
		logger.Warn("Failed to request sync after restore", "error", err)
	}
}

// ============================
// Main logic
// ============================

func printTrashList(entries []utils.TrashEntry) {
	fmt.Println("ID\tWHERE\tDELETED\tPATH")
	for _, entry := range entries {
		fmt.Printf("%s\t%s\t%s\t%s\n", entry.ID, entry.Location, entry.DeletedAt.Format(time.RFC3339), entry.OriginalPath)
	}
}

func runTrashList(root string) int {
	entries, err := utils.ListTrash(root)
	if err != nil {
		logger.Error("Failed to list trash", "error", err)
		return 1
	}
	printTrashList(entries)
	return 0
}

func selectTrashForRestore(entries []utils.TrashEntry, request trashRequest) ([]utils.TrashEntry, []string, bool) {
	byID, missing := selectTrashByIDs(entries, request.ids)
	if request.pattern == "" {
		return uniqueTrashEntries(byID), missing, true
	}
	byPattern := utils.MatchTrash(entries, request.pattern)
	if len(byPattern) == 0 {
		return nil, nil, false
	}
	return uniqueTrashEntries(append(byID, byPattern...)), missing, true
}

func restoreTrashEntries(ctx context.Context, paths appstate.Paths, root string, entries []utils.TrashEntry, missing []string) int {
	drive := driveUntrasherFor(ctx, entries)
	results := utils.RestoreEntries(ctx, root, entries, drive)
	printRestoreResults(results)
	printMissingTrash(missing)

	restored := countRestored(results)
	total := len(results) + len(missing)
	fmt.Printf("Restored %d of %d\n", restored, total)
	if restoredDriveEntry(results) {
		requestSyncAfterDriveRestore(paths)
	}
	if restored < total {
		return 1
	}
	return 0
}

func runTrashRestore(paths appstate.Paths, root string, request trashRequest) int {
	entries, err := utils.ListTrash(root)
	if err != nil {
		logger.Error("Failed to list trash", "error", err)
		return 1
	}
	selected, missing, matched := selectTrashForRestore(entries, request)
	if !matched {
		fmt.Printf("No trash entries match %s\n", request.pattern)
		return 1
	}
	return restoreTrashEntries(context.Background(), paths, root, selected, missing)
}

func runTrashCommand(paths appstate.Paths, root string, request trashRequest) int {
	if request.list {
		return runTrashList(root)
	}
	return runTrashRestore(paths, root, request)
}
