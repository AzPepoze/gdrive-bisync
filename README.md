<p align="center">
  <img src="assets/icon.png" alt="gdrive-bisync icon" width="112">
</p>

<h1 align="center">gdrive-bisync</h1>

<p align="center">Keep a folder on your computer in sync with Google Drive, on Windows and Linux.</p>

```mermaid
flowchart LR
    pc["Folder on this PC"] <--> app["gdrive-bisync"] <--> drive["Google Drive"]
```

- **Both ways:** a change on one side is copied to the other.
- **In the background:** it syncs quietly. A dashboard in the terminal shows activity, errors and deleted files, and holds the settings.
- **Careful with your files:** deleted files go to a trash you can restore from, and unusually large deletions are held back.
- **Several folders and accounts:** each pair of folders is called a **drive** here.

## Install

### Windows

You need Windows 10 or 11. Admin rights are not needed.

1. **Download the program**

   Open the [latest release](https://github.com/AzPepoze/gdrive-bisync/releases/latest) and download the file for your PC from **Assets**:

   | Your PC | File |
   |---|---|
   | Most PCs | `gdrive-bisync_windows_amd64.exe` |
   | PCs with an ARM processor | `gdrive-bisync_windows_arm64.exe` |

2. **Open the file**

   Windows may say that it protected your PC, because the program is not signed. Click **More info**, then **Run anyway**.

The program installs itself, adds **Google Drive Sync** to the Start menu and opens the setup screens. You can delete the downloaded file afterwards.

### Arch Linux (AUR)

The [AUR package](https://aur.archlinux.org/packages/gdrive-bisync-git) builds the latest commit:

```bash
paru -S gdrive-bisync-git
```

### Other Linux

1. **Download the archive**

   Open the [latest release](https://github.com/AzPepoze/gdrive-bisync/releases/latest) and download the file for your system from **Assets**. Its name ends in `linux_amd64.tar.gz` for most PCs, or `linux_arm64.tar.gz` for ARM.

2. **Install it**

   Run this in the folder that holds the archive. On ARM, write `arm64` instead of `amd64`.

   ```bash
   tar -xzf gdrive-bisync_*_linux_amd64.tar.gz
   sudo install -m 0755 gdrive-bisync /usr/local/bin/gdrive-bisync
   ```

## Set up

The setup screens connect your Google account and let you choose what to sync. You need a Google account and a web browser.

On Windows the screens open by themselves. On Linux, start them with:

```bash
gdrive-bisync
```

1. **Google client**

   A free key file that lets this program use Google Drive in your name. The screen takes you through the Google pages that make it:

   - The first page opens by itself, and **Enter** opens the next one. Each page also has a number key and a link.
   - Click **Publish app** when you get to it. Without it, Google signs you out every 7 days.
   - Drop the downloaded file into the window, or let the program find it in your Downloads folder.

2. **Sign in**

   Your browser opens. Choose your Google account and allow access.

   Google may warn you about an unverified app. That app is the one you just made: click **Advanced**, then the **Go to** link.

3. **Folder on this PC**

   Choose the folder that holds your files.

4. **Folder on Google Drive**

   Choose all of My Drive, one folder, or a shared drive.

5. **Check and start**

   See how many files will be uploaded, downloaded or deleted. Nothing is synced until you confirm.

## Keep it running

### Windows

Syncing starts after setup, and again each time Windows starts, unless you turned that off. An icon near the clock shows how it goes:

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

A background service keeps your files in sync and starts when you log in.

1. **Add the service**

   Skip this step if you installed the Arch package, which already has it.

   ```bash
   gdrive-bisync --install-service
   ```

2. **Start it**

   ```bash
   systemctl --user enable --now gdrive-bisync
   ```

3. **Check that it runs**

   ```bash
   systemctl --user status gdrive-bisync
   ```

   You should see `active (running)`.

The service syncs the first drive. For another drive, keep this running in a terminal, with the drive's name instead of `Work`:

```bash
gdrive-bisync --daemon --drive "Work"
```

## Dashboard

On Windows, click the icon near the clock. On Linux, run:

```bash
gdrive-bisync
```

| Key | Action |
|:---:|---|
| `1`–`8` | Open a page |
| `Tab`, `←` `→` | Next or previous page |
| `↑` `↓` | Scroll, or move in a list |
| `[` `]` | Show another drive |
| `s` | Sync now |
| `d` | Preview a sync without changing files |
| `p` | Pause or resume |
| `/` | Filter activity, logs and trash |
| `e` | Show only errors |
| `f` | Hide or show file paths |
| `Esc` | Clear the filter |
| `?` | Help |
| `q` | Close the dashboard. Syncing goes on |

The **Settings** page changes folders, deletion limits, notifications and more. It also adds and removes drives. Removing a drive keeps its files on both sides.

## Command usage

```bash
gdrive-bisync [options]
```

Without options in a terminal, it opens the dashboard, or the setup screens if nothing is set up yet.

| Option | Default | Description |
|---|---|---|
| `--drive` | first drive | Name of the drive to use. Works with the other options |
| `--status` | off | Show the sync status |
| `--dry-run` | off | Show what a sync would do, without changing files |
| `--pause` | off | Pause syncing |
| `--resume` | off | Resume syncing |
| `--trash-list` | off | List deleted files that can be restored |
| `--trash-restore` | none | Restore deleted files by ID, separated by commas |
| `--trash-restore-path` | none | Restore deleted files whose path or parent folder matches a pattern |
| `--tui` | off | Open the dashboard |
| `--add-drive` | off | Open the setup screens to add a drive |
| `--daemon` | off | Sync one drive in this terminal until you stop it |
| `-l --show-logs` | off | Print the logs in the terminal |
| `--allow-unsafe-deletes` | off | Sync without the [deletion limits](docs/safety.md#allow-a-large-deletion) |
| `-f --force` | off | Delete the saved sync state and start with a fresh sync |
| `-s --setup` | off | Connect a Google account without the setup screens |
| `--install-service` | off | Add the background service (Linux only) |
| `--uninstall-service` | off | Remove the background service (Linux only) |
| `--tray` | off | Sync every drive and show the icon near the clock (Windows only) |
| `--uninstall` | off | Remove the program and keep all synced files (Windows only) |
| `-h --help` | off | Show every option |

On Windows, open **PowerShell** and use the full path of the program:

```powershell
& "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe" --status
```

## Uninstall

Your synced files stay on both sides.

### Windows

1. Open **Settings > Apps > Installed apps**.
2. Find **gdrive-bisync** and choose **Uninstall**.

Your settings stay too, in case you install it again.

### Linux

1. **Stop the service**

   ```bash
   systemctl --user disable --now gdrive-bisync
   ```

2. **Remove the program**

   If you installed the Arch package:

   ```bash
   sudo pacman -R gdrive-bisync-git
   ```

   If you installed from a release archive:

   ```bash
   gdrive-bisync --uninstall-service
   sudo rm /usr/local/bin/gdrive-bisync
   ```

## Common problems

- **Google signed me out after a week:** the app is still in testing. Open the [audience page](https://console.cloud.google.com/auth/audience) and click **Publish app**. Then choose **Google account** on the dashboard's **Settings** page to sign in again.
- **Google says access is blocked:** check that the client has the type **Desktop app**, and that the Google Drive API is turned on in the same project.
- **Syncing stopped and asks for an update:** a newer release is more than 24 hours old. [Update the program](docs/updates.md).
- **Deleted files are not deleted on the other side:** the deletion was larger than the limit, so it is held back. [Allow a large deletion](docs/safety.md#allow-a-large-deletion).
- **A file is not synced:** some kinds of files are left out. See [what is not synced](docs/safety.md#what-is-not-synced).
- **The window closed with an error:** the message box names the folder with the log files.
- **I want to see the logs:** open the dashboard's **Logs** page. On Linux, you can also run:

  ```bash
  journalctl --user -u gdrive-bisync -f
  ```

Something else? [Open an issue](https://github.com/AzPepoze/gdrive-bisync/issues).

## More

| Page | What it covers |
|---|---|
| [Restore deleted files](docs/restore-files.md) | Get files back from the trash |
| [Safety](docs/safety.md) | Deletion limits, moved files, and what is not synced |
| [Settings](docs/settings.md) | Every setting, and where it is saved |
| [Updates](docs/updates.md) | How to update, and what happens if you wait |
| [Contributing](docs/contributing.md) | Build, test and change the program |
