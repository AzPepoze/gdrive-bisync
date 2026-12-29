# Contributing to gdrive-bisync

Thanks for helping improve gdrive-bisync. Bug fixes, tests, documentation, and focused features are welcome.

## Before you start

- Search existing issues and pull requests first.
- Open an issue before starting a large feature or major redesign.
- Never include OAuth credentials, tokens, Drive IDs, or private filenames in code, tests, screenshots, or logs.
- Test against a temporary Drive folder, never your main Drive.

## Make a change

You will fork the project, change it on your own branch, and open a pull request against `main`. You need Git, Make, Go 1.25 or newer, and [golangci-lint](https://golangci-lint.run/docs/welcome/install/).

### 1. Fork and clone

Fork the project on GitHub, then run this with your GitHub name instead of `YOUR_USERNAME`:

```bash
git clone https://github.com/YOUR_USERNAME/gdrive-bisync.git
cd gdrive-bisync
git remote add upstream https://github.com/AzPepoze/gdrive-bisync.git
```

### 2. Run it from source

```bash
make dev
```

This opens the dashboard, or the setup screens if nothing is set up yet. `make dev` is a shortcut for `go run ./cmd/gdrive-bisync`. Pass options with `ARGS`:

```bash
make dev ARGS="--dry-run"
```

### 3. Start a branch from the latest `main`

```bash
git fetch upstream
git switch -c fix/short-description upstream/main
```

Use a clear branch name:

```text
fix/prevent-duplicate-upload
feat/sync-progress
docs/setup-guide
test/trash-restore
```

### 4. Make a focused change

- Keep the pull request limited to one problem.
- Add regression tests for bug fixes.
- Preserve unrelated code and behavior.
- Update the docs in the same pull request:

| What changed | Where to write it |
|---|---|
| Options, install, setup, dashboard keys | `README.md` |
| A setting or its default | `docs/settings.md` |
| Deletion limits, moves, files that are not synced | `docs/safety.md` |
| Trash and restore | `docs/restore-files.md` |
| Update rules | `docs/updates.md` |
| Contributor and internal details | This page |

### 5. Check your work

```bash
make check
```

`make check` verifies formatting and Go modules, runs `golangci-lint`, unit and integration tests, the race detector, `go vet`, and Linux/Windows builds.

To format code before running the checks:

```bash
gofmt -w $(git ls-files '*.go')
```

Changes involving deletion, trash, path handling, locking, downloads, or sync-state persistence need targeted tests because those areas protect user data.

### 6. Commit and push

Use a short commit message that explains the result:

```text
fix: prevent duplicate watcher uploads
feat: show retry progress in TUI
docs: clarify OAuth setup
```

Then push your branch:

```bash
git push -u origin fix/short-description
```

### 7. Open a pull request

Open the pull request with:

- Base repository: `AzPepoze/gdrive-bisync`
- Base branch: `main`
- Compare branch: your feature branch

Include:

- What problem it fixes
- What changed
- How you tested it
- Any user-visible behavior or configuration changes
- Screenshots for TUI changes, with private paths hidden

## Pull request checklist

- [ ] The pull request targets `main`.
- [ ] The change is focused and does not include unrelated formatting.
- [ ] Tests cover new behavior or the reported bug.
- [ ] Unit tests and the race detector pass.
- [ ] `golangci-lint` and `go vet` pass.
- [ ] Linux and Windows builds succeed.
- [ ] User-facing changes are documented.
- [ ] No private data, credentials, or tokens are included.

## Safety expectations

gdrive-bisync handles user files. Prefer stopping safely over guessing.

- Do not bypass deletion limits implicitly.
- Do not permanently delete files when trash is available.
- Keep writes atomic where possible.
- Validate that paths remain inside the sync root.
- Return and test errors from destructive operations.
- Avoid logging private filenames in tests or examples.

## Review

Maintainers may request smaller commits, more tests, or a safer design. Address review comments on the same branch; the pull request updates automatically when you push new commits.

## Project layout

| Path | Responsibility |
|---|---|
| `cmd/gdrive-bisync` | Commands, and the wiring of installer, tray, dashboard and setup |
| `cmd/gdrive-bisync/winres` | Windows icon and manifest. The manifest stops Windows from opening a console for the tray |
| `internal/api` | Google Drive and OAuth |
| `internal/appstate` | Runtime status, events, locks, and controls |
| `internal/config` | Settings file of one drive |
| `internal/core` | Sync planning and execution |
| `internal/daemon` | The process that keeps one drive in sync |
| `internal/desktop` | Windows installer, shortcut, terminal window, dialogs and notifications |
| `internal/drives` | The list of drives and accounts, and where their files are |
| `internal/store` | Sync database and backups |
| `internal/services` | Logging, notifications, scanning, and systemd |
| `internal/supervisor` | Runs one hidden daemon per drive for the tray |
| `internal/tray` | Windows tray icon and menu |
| `internal/tui` | Bubble Tea dashboard, settings and setup screens |
| `internal/update` | Release check, version block, and detection of a replaced program file |
| `internal/utils` | Trash, restore, and path helpers |
| `packaging/systemd` | The systemd user service shipped by packages and release archives |
| `packaging/arch` | The Arch `PKGBUILD` of `gdrive-bisync-git`, which builds the latest commit |
| `.goreleaser.yaml` | Release archives and checksums, built by `.github/workflows/release.yml` on each `v*` tag |

## Packaging and releases

### Build and install from source

```bash
go build -o gdrive-bisync ./cmd/gdrive-bisync
sudo install -m 0755 gdrive-bisync /usr/local/bin/gdrive-bisync
```

### Build the Arch package from your clone

```bash
cd packaging/arch/gdrive-bisync-git
GDRIVE_BISYNC_SOURCE=file://$PWD/../../.. makepkg -si
```

### Change the Windows icon or manifest

After changing `assets/icon.png` or a file in `cmd/gdrive-bisync/winres`, rebuild the `.syso` files that hold them:

```bash
cd cmd/gdrive-bisync
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64,arm64
```

### Try a release without publishing

```bash
go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean --skip=publish
```

### Publish a release

Every build sets its version with `-ldflags "-X gdrive-bisync/internal/update.Version=X.Y.Z"`. A build without it never checks for updates.

A published release stops syncing on all older versions after 24 hours, so update the AUR package soon after the tag.

When you tag a new release, also update `gdrive-bisync-git` on the AUR. Without that, `paru -Syu` does not offer the new version. In a clone of its AUR repository, run this, then commit and push:

```bash
makepkg --nobuild
makepkg --printsrcinfo > .SRCINFO
```

## Sync state

- `FileMetadata.RemoteMD5Checksum` is the content that was last equal on both sides. Both sides are compared with it. The `Local*` fields only save the hash of the local file.
- Raise `scanVersion` in `internal/core/scope.go` when older versions may have saved an incomplete Drive file list. It forces one full scan after the update.
- `internal/core/regression_test.go` has an in-memory Drive for tests that run several sync cycles.

---

[Back to the README](../README.md)
