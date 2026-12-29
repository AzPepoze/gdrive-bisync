# Settings

Most settings are on the dashboard's **Settings** page. All of them are also in a file, for the few that the page does not show.

## On the Settings page

Open the dashboard and press `7`. The page changes the drive that is shown. `[` and `]` show another drive.

| Setting | What it does |
|---|---|
| **Name** | The name of this drive |
| **Folder on this PC**, **Folder on Google Drive** | The two folders kept in sync |
| **Google account** | Sign in to Google again |
| **Check for changes every** | How often to look for changes on Google Drive |
| **Stop when deleting over**, **or more than** | The [deletion limits](safety.md#allow-a-large-deletion), as a number of files and a percentage |
| **Notifications** | Show desktop notifications |
| **Ignored files** | Files and folders to leave out |
| **Start with Windows** | Start syncing when Windows starts (Windows only) |
| **Add another drive**, **Remove this drive** | Removing a drive keeps its files on both sides |

## In the settings file

Each drive has its own file:

| Drive | Settings file |
|---|---|
| First one | `~/.config/gdrive-bisync/config/config.json` |
| Others | `~/.config/gdrive-bisync/drives/drive-2/config.json`, then `drive-3` and so on |

`~` is your user folder. On Windows that is, for example, `C:\Users\you`.

> [!WARNING]
> Change the two folders on the **Settings** page only. It compares the new folders first, so nothing is deleted by mistake.

A setting that is not in the file keeps its default. See the [example file](../config/config.example.json).

### Syncing

| Setting | Default | Meaning |
|---|---:|---|
| `LOCAL_SYNC_PATH` | `~/GoogleDrive` | Folder on this PC |
| `REMOTE_FOLDER_ID` | `root` | ID of the folder on Google Drive. `root` is all of My Drive |
| `PERIODIC_SYNC_INTERVAL_MS` | `60000` | Time between checks, in milliseconds. The default is 60 seconds |
| `WATCH_DEBOUNCE_DELAY` | `5000` | How long a changed file must be left alone before it is synced, in milliseconds |
| `ignore` | dependency and cache folders | Paths to ignore, as [regular expressions](https://github.com/google/re2/wiki/Syntax). Your list replaces the default one |

The default `ignore` list covers `node_modules`, `.venv`, `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.cache`, `.gradle`, `.next` and `.parcel-cache`.

### Safety

| Setting | Default | Meaning |
|---|---:|---|
| `MAX_DELETIONS_PER_SYNC` | `20` | Hold back deletions above this number of files. `0` turns this limit off |
| `MAX_DELETION_PERCENT` | `5` | Hold back deletions above this percentage of files. `0` turns this limit off |
| `DATABASE_BACKUP_COUNT` | `5` | How many backups of the sync state to keep |

### Notifications and logs

| Setting | Default | Meaning |
|---|---:|---|
| `DESKTOP_NOTIFICATIONS` | `true` | Show important notifications |
| `NOTIFICATION_COOLDOWN_MS` | `1800000` | Time before the same notification can show again, in milliseconds. The default is 30 minutes |
| `SHOW_LOGS` | `false` | Print the logs in the terminal |

### Speed

| Setting | Default | Meaning |
|---|---:|---|
| `MAX_CONCURRENT_SCANS` | `20` | Drive folders to read at the same time |
| `MAX_CONCURRENT_DOWNLOADS` | `20` | Files to download at the same time |
| `MAX_CONCURRENT_UPLOADS` | `10` | Files to upload at the same time |
| `MAX_RETRIES` | `10` | Tries when reading a Drive folder fails |

### File names

These files are in the synced folder on this PC and are never uploaded.

| Setting | Default | Meaning |
|---|---|---|
| `DB_FILE_NAME` | `.gdrive-bisync.db` | The sync state: what was last equal on both sides |
| `METADATA_FILE_NAME` | `.gdrive-bisync-metadata.json` | Saved state that `--force` also removes |
| `STATE_FILE_NAME` | `.gdrive-bisync-state.json` | Saved state that `--force` also removes |

---

[Back to the README](../README.md)
