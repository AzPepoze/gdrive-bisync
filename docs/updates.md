# Updates

gdrive-bisync tells you about a new release, and stops syncing if you wait more than 24 hours. This page shows how to update and what happens until then.

## Update on Windows

1. **Open the download page**

   Right-click the icon near the clock and choose **Update available…**.

2. **Download the new file and open it**

   It replaces the old version and keeps your settings.

## Update on Linux

1. **Install the new version the way you installed the old one**

   With the Arch package:

   ```bash
   paru -S gdrive-bisync-git
   ```

   With a release archive, download the new one from the [latest release](https://github.com/AzPepoze/gdrive-bisync/releases/latest), then run this in the folder that holds it. On ARM, write `arm64` instead of `amd64`.

   ```bash
   tar -xzf gdrive-bisync_*_linux_amd64.tar.gz
   sudo install -m 0755 gdrive-bisync /usr/local/bin/gdrive-bisync
   ```

2. **Let it restart**

   The background service restarts by itself within a few minutes. If you started gdrive-bisync yourself, restart it.

## What happens after a new release

It checks for a new release when it starts and every 6 hours.

```mermaid
flowchart TB
    release["A new release is published"] --> notice["You get a notification, and syncing goes on"]
    notice --> wait{"Updated within 24 hours?"}
    wait -->|Yes| fine["Syncing goes on"]
    wait -->|No| stop["Syncing stops until you update"]
```

- **While syncing is stopped:** the dashboard, `--status`, `--dry-run` and restoring deleted files keep working.
- **No internet, or GitHub is down:** syncing continues, unless the last successful check already requires an update.

---

[Back to the README](../README.md)
