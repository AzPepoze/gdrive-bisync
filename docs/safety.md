# Safety

How gdrive-bisync protects your files, what it does with moved files, and what it leaves out.

## How your files are protected

| What happens | What gdrive-bisync does |
|---|---|
| A file is deleted on Google Drive | The copy on this computer goes to a trash you can [restore from](restore-files.md) |
| A file is deleted on this computer | The copy on Google Drive goes to the Google Drive trash |
| A file changed on both sides, and the Drive version wins | Your local version goes to the trash |
| Many files are deleted at once | The deletions are held back, and everything else keeps syncing |
| A download or a save of the sync state is interrupted | The old version stays whole. It is replaced only once the new one is complete |

Not sure what a sync will do? This shows it without changing any file:

```bash
gdrive-bisync --dry-run
```

## Allow a large deletion

By default, deletions are held back when one sync would delete more than 20 files, or more than 5% of the files on one side. Every file in a deleted folder counts.

If you did mean to delete that much, check the plan first, then run one sync without the limits.

### Windows

1. **Stop syncing**

   Right-click the icon near the clock and choose **Quit**.

2. **Check the plan**

   Open **PowerShell** and run:

   ```powershell
   & "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe" --dry-run
   ```

   This lists what would be deleted. Go on only if the list is right.

3. **Sync without the limits**

   ```powershell
   & "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe" --allow-unsafe-deletes --show-logs
   ```

   Press `Ctrl+C` after you see `Sync cycle finished`.

4. **Start syncing again**

   Open **Google Drive Sync** from the Start menu.

### Linux

1. **Stop syncing**

   ```bash
   systemctl --user stop gdrive-bisync
   ```

2. **Check the plan**

   ```bash
   gdrive-bisync --dry-run
   ```

   This lists what would be deleted. Go on only if the list is right.

3. **Sync without the limits**

   ```bash
   gdrive-bisync --allow-unsafe-deletes --show-logs
   ```

   Press `Ctrl+C` after you see `Sync cycle finished`.

4. **Start syncing again**

   ```bash
   systemctl --user start gdrive-bisync
   ```

To change the limits for good, use the dashboard's **Settings** page.

## Moves and renames

| What you do | What happens on Google Drive |
|---|---|
| Move or rename a file | It stays the same Drive file, so its links and version history stay |
| Move or rename a folder | It stays the same Drive folder, if all of its synced files are unchanged |
| Move a folder after editing or deleting a file in it, before the next sync | The unchanged files move one by one into a new folder |
| Move a file and edit it on this computer, before the next sync | It is uploaded as a new file, and the old copy goes to the Google Drive trash |

## What is not synced

- **Google Docs, Sheets, Slides and shortcuts:** they stay on Drive, and so does the folder they are in.
- **Links to folders** (symbolic links): left out. Links to files are synced as normal files.
- **Drive files with `/` in their name.**
- **Ignored files:** dependency and cache folders such as `node_modules`. You can change the list in the [settings](settings.md).

On Windows, also:

- **Names that Windows cannot store**, such as `a:b` or `CON`.
- **Names that differ only in upper and lower case:** one of the two is synced.
- **A rename on the PC that changes only upper and lower case:** Drive keeps the old spelling.

---

[Back to the README](../README.md)
