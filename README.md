# gdrive-bisync

Keep a folder on your computer in sync with Google Drive.

It runs quietly in the background and includes a terminal dashboard for checking activity, errors, and deleted files.

## Install

Arch Linux (AUR):

```bash
paru -S gdrive-bisync       # latest release
paru -S gdrive-bisync-git   # latest commit
```

Other Linux and Windows: download the archive for your system from the [latest release](https://github.com/AzPepoze/gdrive-bisync/releases/latest), unpack it, and put `gdrive-bisync` on your `PATH`:

```bash
tar -xzf gdrive-bisync_*_linux_amd64.tar.gz
sudo install -m 0755 gdrive-bisync /usr/local/bin/gdrive-bisync
```

## Set up

1. Enable the Google Drive API in the [Google Cloud Console](https://console.cloud.google.com/).
2. Create an OAuth client for a **Desktop app**.
3. Download its JSON file.
4. Run:

```bash
mkdir -p ~/.config/gdrive-bisync/config
cp ~/Downloads/YOUR_FILE.json ~/.config/gdrive-bisync/config/credentials.json
```

5. Create `~/.config/gdrive-bisync/config/config.json`:

On Windows, use `%USERPROFILE%\.config\gdrive-bisync\config\` instead.

```json
{
  "LOCAL_SYNC_PATH": "~/GoogleDrive",
  "REMOTE_FOLDER_ID": "root"
}
```

6. Connect your Google account:

```bash
gdrive-bisync --setup
```

7. Preview the first sync:

```bash
gdrive-bisync --dry-run
```

## Run

Start the background service.

If you installed the Arch package, the service is already installed:

```bash
systemctl --user enable --now gdrive-bisync
```

If you installed from a release archive, install the service first:

```bash
gdrive-bisync --install-service
systemctl --user enable --now gdrive-bisync
```

Open the dashboard:

```bash
gdrive-bisync
```

The dashboard shows sync health, progress, recent activity, logs, trash, and safety information.

| Key | Action |
|:---:|---|
| `1`–`7` | Change page |
| `s` | Sync now |
| `d` | Preview a dry run |
| `p` | Pause or resume |
| `f` | Hide or show file paths |
| `x` | Restore from trash |
| `?` | Help |
| `q` | Close the dashboard |

## Updates

gdrive-bisync checks for a new release when it starts and every 6 hours.

- **New release found:** you get a notification, and syncing continues for 24 hours after the release was published.
- **After 24 hours:** syncing stops until you update. The dashboard, `--status`, `--dry-run` and trash restore keep working.
- **No internet or GitHub is down:** syncing continues, unless the last successful check already requires an update.

Update the same way you installed it. The background service restarts by itself within a few minutes. If you started gdrive-bisync yourself, restart it.

## Useful commands

| Command | What it does |
|---|---|
| `gdrive-bisync --status` | Show current sync status |
| `gdrive-bisync --dry-run` | Preview changes safely |
| `gdrive-bisync --pause` | Pause syncing |
| `gdrive-bisync --resume` | Resume syncing |
| `gdrive-bisync --trash-list` | Show recoverable deleted files |
| `gdrive-bisync --trash-restore ID1,ID2` | Restore one or more deleted files by ID |
| `gdrive-bisync --trash-restore-path 'Work/career *'` | Restore every deleted file whose path or parent folder matches |
| `journalctl --user -u gdrive-bisync -f` | Follow service logs |

### Restore deleted files

- `--trash-list` shows files deleted on this computer (`local`) and on Google Drive (`drive`) in the `WHERE` column.
- Restore by ID with a comma-separated list:

```bash
gdrive-bisync --trash-list
gdrive-bisync --trash-restore ID1,ID2
```

- Restore by path with a pattern:

```bash
gdrive-bisync --trash-restore-path 'Work/career *'
```

- Restored Drive files download again on the next sync.

Run `gdrive-bisync --help` to see every option.

## Configuration

Most users only need these two settings:

| Setting | Default | Meaning |
|---|---:|---|
| `LOCAL_SYNC_PATH` | `~/GoogleDrive` | Folder on your computer |
| `REMOTE_FOLDER_ID` | `root` | Google Drive folder to sync |

`root` means your entire **My Drive**. To sync one folder, use the ID from its URL:

```text
https://drive.google.com/drive/folders/FOLDER_ID
```

Common optional settings:

| Setting | Default | Meaning |
|---|---:|---|
| `PERIODIC_SYNC_INTERVAL_MS` | `60000` | Check Drive every 60 seconds |
| `MAX_DELETIONS_PER_SYNC` | `20` | Stop unexpectedly large deletions |
| `MAX_DELETION_PERCENT` | `5` | Maximum deletion percentage |
| `DATABASE_BACKUP_COUNT` | `5` | Number of state backups to keep |
| `DESKTOP_NOTIFICATIONS` | `true` | Show important Linux notifications |
| `ignore` | dependency and cache folders | Path patterns to ignore. Your list replaces the default one |

See [config/config.example.json](config/config.example.json) for every setting.

## Moves and renames

- A moved or renamed file keeps its Google Drive item, so its links and version history stay.
- A folder keeps its Drive item when all of its synced files are unchanged. If one was edited or deleted before the sync, the unchanged files move one by one into a new folder.
- A file that you move and edit on this computer before the next sync is uploaded again as a new file, and the old copy goes to Google Drive trash.

## Safety

- Use `--dry-run` whenever you are unsure.
- Large deletions are held back while everything else keeps syncing. Every file in a deleted folder counts.
- If a file changed on both sides and the Drive version wins, your local version goes to recoverable trash.
- Local deletions go to recoverable trash.
- Remote deletions use Google Drive trash.
- Downloads and sync-state updates are atomic.

### Allow a large deletion

Check the plan first, then run one sync without the limit:

```bash
systemctl --user stop gdrive-bisync
gdrive-bisync --dry-run
gdrive-bisync --allow-unsafe-deletes --show-logs
```

Press `Ctrl+C` after `Sync cycle finished`, then start the service again:

```bash
systemctl --user start gdrive-bisync
```

## What is not synced

- Google Docs, Sheets, Slides and shortcuts. They stay on Drive, and so does the folder they are in.
- Links to folders. Links to files are synced as normal files.
- Drive files with `/` in their name.

For development information, see [CONTRIBUTING.md](CONTRIBUTING.md).
