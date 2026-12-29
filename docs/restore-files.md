# Restore deleted files

A file that a sync deletes goes to a trash first, so you can get it back. This page shows how to restore it from the dashboard or with a command. You need gdrive-bisync installed and set up.

## From the dashboard

1. **Open the dashboard**

   On Windows, click the icon near the clock. On Linux, run:

   ```bash
   gdrive-bisync
   ```

2. **Open the Trash page**

   Press `4`.

3. **Choose the files**

   | Key | Action |
   |:---:|---|
   | `↑` `↓` | Move in the list |
   | `Space` | Mark a file |
   | `a` | Mark all files shown |
   | `/` | Filter the list |

4. **Restore them**

   Press `Enter`, then `y`. Without marks, this restores the file you are on.

A file restored on Google Drive is downloaded again by the next sync.

## With a command

On Windows, open **PowerShell** and write `& "$env:LOCALAPPDATA\Programs\gdrive-bisync\gdrive-bisync.exe"` instead of `gdrive-bisync`.

1. **List the deleted files**

   ```bash
   gdrive-bisync --trash-list
   ```

   The `WHERE` column says where the file was deleted: `local` is this computer, `drive` is Google Drive.

2. **Restore the files you want**

   By ID, from the `ID` column. Replace `ID1,ID2` with your own, separated by commas:

   ```bash
   gdrive-bisync --trash-restore ID1,ID2
   ```

   Or every file whose path or parent folder matches a pattern, where `*` stands for any text:

   ```bash
   gdrive-bisync --trash-restore-path 'Work/career *'
   ```

   The last line says how many files were restored, for example `Restored 2 of 2`.

With several drives, add the drive's name:

```bash
gdrive-bisync --trash-list --drive "Work"
```

---

[Back to the README](../README.md)
