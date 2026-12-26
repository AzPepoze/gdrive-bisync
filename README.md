# gdrive-bisync

Keep a folder on your computer in sync with Google Drive.

It runs quietly in the background. A terminal dashboard shows activity, errors and deleted files, and holds all settings.

You can sync several folders, from several Google accounts. Each pair of folders is called a **drive** here.

## Install

### Windows

You need Windows 10 or 11. Admin rights are not needed.

1. Download [gdrive-bisync_windows_amd64.exe](https://github.com/AzPepoze/gdrive-bisync/releases/latest/download/gdrive-bisync_windows_amd64.exe). For a PC with an ARM processor, download [gdrive-bisync_windows_arm64.exe](https://github.com/AzPepoze/gdrive-bisync/releases/latest/download/gdrive-bisync_windows_arm64.exe).
2. Open the file. Windows may say that it protected your PC, because the program is not signed: click **More info**, then **Run anyway**.

The program installs itself, adds **Google Drive Sync** to the Start menu and opens the setup screens. You can delete the downloaded file afterwards.

### Arch Linux (AUR)

The latest release:

```bash
paru -S gdrive-bisync
```

Or the latest commit:

```bash
paru -S gdrive-bisync-git
```

### Other Linux

Download the archive for your system from the [latest release](https://github.com/AzPepoze/gdrive-bisync/releases/latest), then run this in the folder that holds it:

```bash
tar -xzf gdrive-bisync_*_linux_amd64.tar.gz
sudo install -m 0755 gdrive-bisync /usr/local/bin/gdrive-bisync
```

## Set up

On Windows the setup screens open by themselves. On Linux, start them with:

```bash
gdrive-bisync
```

The screens guide you through five steps:

1. **Google client:** a free key file that lets this program use Google Drive in your name. The first Google page opens by itself, and **Enter** opens the next one. Each page also has a number key and a link. Drop the downloaded file into the window, or let the program find it in your Downloads folder.
2. **Sign in:** your browser opens. Choose your Google account and allow access. Google may warn you about an unverified app. That app is the one you just made: click **Advanced**, then the **Go to** link.
3. **Folder on this PC:** choose the folder that holds your files.
4. **Folder on Google Drive:** choose all of My Drive, one folder, or a shared drive.
5. **Check and start:** see how many files will be uploaded, downloaded or deleted. Nothing is synced until you confirm.

> [!IMPORTANT]
> In step 1, do click **Publish app** on the Google page. Without it, Google signs you out every 7 days.

## Run

### Windows

After setup, an icon near the clock shows that syncing runs. It starts with Windows, unless you turned that off.

| Icon | Meaning |
|---|---|
| Green with a check mark | Everything is up to date |
| Blue with arrows | Syncing now |
| Grey with two bars | Paused |
| Red with an exclamation mark | A problem. Open the dashboard to see it |

- **Click the icon** to open the dashboard.
- **Right-click it** to sync now, pause, open a folder, add another drive, or quit.
- **No icon?** Windows may hide it behind the **^** arrow next to the clock.

### Linux

If you installed the Arch package, start the background service:

```bash
systemctl --user enable --now gdrive-bisync
```

If you installed from a release archive, install the service first:

```bash
gdrive-bisync --install-service
systemctl --user enable --now gdrive-bisync
```

The service syncs the first drive. For another drive, keep this running in a terminal, with the drive's name:

```bash
gdrive-bisync --daemon --drive "Work"
```

Open the dashboard:

```bash
gdrive-bisync
```

## Dashboard

| Key | Action |
|:---:|---|
| `1`–`8` | Change page |
| `[` and `]` | Show another drive |
| `s` | Sync now |
| `d` | Preview a dry run |
| `p` | Pause or resume |
| `f` | Hide or show file paths |
| `?` | Help |
| `q` | Close the dashboard. Syncing goes on |

The **Settings** page changes folders, how often to check, deletion limits, notifications and ignored files. It also adds and removes drives and signs in to Google again. Removing a drive keeps its files on both sides.
## Updates

gdrive-bisync checks for a new release when it starts and every 6 hours.

- **New release found:** you get a notification, and syncing continues for 24 hours after the release was published.
- **After 24 hours:** syncing stops until you update. The dashboard, `--status`, `--dry-run` and trash restore keep working.
- **No internet or GitHub is down:** syncing continues, unless the last successful check already requires an update.

- **Windows:** right-click the icon near the clock and choose **Update available…**. Download the new file and open it. It replaces the old version and keeps your settings.
- **Linux:** update the same way you installed it. The background service restarts by itself within a few minutes. If you started gdrive-bisync yourself, restart it.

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
| `journalctl --user -u gdrive-bisync -f` | Follow service logs (Linux) |

On Windows, open **PowerShell** and use the full path of the program:

```powershell
& "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe" --status
```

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

- With several drives, add `--drive` and the drive's name to any command:

```bash
gdrive-bisync --status --drive "Work"
```

Run `gdrive-bisync --help` to see every option.

## Configuration

The dashboard's **Settings** page covers what most people need, so you can skip this part.

Every setting is also in a file, one per drive. On Windows, `~` is your user folder, for example `C:\Users\you`.

| Drive | Settings file |
|---|---|
| First one | `~/.config/gdrive-bisync/config/config.json` |
| Others | `~/.config/gdrive-bisync/drives/drive-2/config.json`, then `drive-3` and so on |

Change folders on the **Settings** page only. It compares the new folders first, so nothing is deleted by mistake.

Common settings:

| Setting | Default | Meaning |
|---|---:|---|
| `PERIODIC_SYNC_INTERVAL_MS` | `60000` | Check Drive every 60 seconds |
| `MAX_DELETIONS_PER_SYNC` | `20` | Stop unexpectedly large deletions |
| `MAX_DELETION_PERCENT` | `5` | Maximum deletion percentage |
| `DATABASE_BACKUP_COUNT` | `5` | Number of state backups to keep |
| `DESKTOP_NOTIFICATIONS` | `true` | Show important notifications |
| `ignore` | dependency and cache folders | Path patterns to ignore, as regular expressions. Your list replaces the default one |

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

Check the plan first, then run one sync without the limit.

On Windows, right-click the icon near the clock and choose **Quit**. Then open **PowerShell** and run:

```powershell
& "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe" --dry-run
& "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe" --allow-unsafe-deletes --show-logs
```

Press `Ctrl+C` after `Sync cycle finished`, then open **Google Drive Sync** from the Start menu.

On Linux, run:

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
- On Windows: Drive files with a name that Windows cannot store, such as `a:b` or `CON`. Of two names that differ only in upper and lower case, one is synced.
- On Windows: a rename on the PC that changes only upper and lower case. Drive keeps the old spelling.

## Uninstall

On Windows, open **Settings > Apps > Installed apps**, find **gdrive-bisync** and choose **Uninstall**. Your synced files and your settings stay.

On Linux, stop the service, then remove the program the way you installed it:

```bash
gdrive-bisync --uninstall-service
```

## Common problems

- **Google signed me out after a week:** the app is still in testing. Open the [audience page](https://console.cloud.google.com/auth/audience), click **Publish app**, then choose **Google account** on the dashboard's **Settings** page to sign in again.
- **Google says access is blocked:** check that the client has the type **Desktop app** and that the Google Drive API is turned on in the same project.
- **The window closed with an error:** the message box names the folder with the log files.

Something else? [Open an issue](https://github.com/AzPepoze/gdrive-bisync/issues).

For development information, see [CONTRIBUTING.md](CONTRIBUTING.md).
