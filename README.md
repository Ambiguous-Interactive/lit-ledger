# lit-ledger

Library Management Software!

## Features

- **First-class Calibre integration**: register a Calibre library during the setup wizard and the app runs an initial sync automatically; every imported ebook appears in the Library with a `Calibre` source badge.
- **Source-discoverable UI**: every book carries a persisted `source` (Calibre, LibraryThing, Manual, Ebook Sync, CSV, JSON). Filter the Library by source, jump from the Dashboard's "By source" stat strip into a pre-filtered view, and see a per-book badge everywhere a title renders.
- **Calibre Library Backup**: integrated into `/settings#backups` alongside manual database backups, with verification, retention, and bandwidth controls. The legacy `/backup/calibre` URL and `mega-backup` API prefix keep working for one release as redirects.
- **In-app filesystem picker**: every path input across the wizard, settings, sync, and backup flows uses the allowlisted server-side file browser, so users never hand-type paths.

## Setup / First Run

On first launch, the app presents a setup wizard that lets operators:

- Pick the data directory for lit-ledger (via the in-app file picker).
- Optionally enable Calibre integration with an explicit toggle; leaving the toggle off skips all Calibre configuration — no library paths are required. Enabling it triggers an initial sync as soon as the wizard finishes, so Calibre ebooks show up in the Library without any extra clicks.
- Configure ebook sync and backup paths through the same file picker used elsewhere in the UI.

The wizard can be revisited later from the Settings page, which mirrors every wizard input.

## Environment Variables

| Variable          | Description                                                                                                                                                                                        |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `FS_BROWSE_ROOTS` | Additional filesystem roots to expose to the in-app file picker. Colon-separated on Linux and macOS, semicolon-separated on Windows. Each entry must be an absolute path to an existing directory. |

`FS_BROWSE_ROOTS` is additive: the file picker always allows the current user's `$HOME`, the configured data directory, and platform-standard mount points (`/mnt` and `/media` on Linux; `/Volumes` on macOS). Requests outside the resulting allowlist are rejected with HTTP 403.

Examples:

```sh
# Linux: expose an external drive and a network mount
export FS_BROWSE_ROOTS="/srv/books:/data/ebooks"

# macOS: expose a secondary internal volume
export FS_BROWSE_ROOTS="/Volumes/Archive:/Users/Shared/Library"
```

Security note: any directory listed in `FS_BROWSE_ROOTS` is reachable through the file-picker UI for any authenticated operator. Only expose directories you are comfortable letting UI users enumerate.

## Configuration

Runtime configuration is persisted in the `app_config` SQLite table and can be edited via the Settings page or the `PUT /api/config/:key` endpoint. Notable keys:

| Key                       | Type                           | Notes                                                                                                                                                                                                                                     |
| ------------------------- | ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `data_directory_override` | string (absolute path)         | If set, the server uses this path instead of the default data directory on startup. **Restart required** after changing. Setting it to an empty value deletes the override.                                                               |
| `calibre_enabled`         | boolean (`"true"` / `"false"`) | Master toggle for Calibre integration. Defaults to `false`. When `false`, the Calibre section is hidden in the UI; existing libraries are preserved (not deleted) so re-enabling restores them. Treat missing or empty values as `false`. |

The `data_directory_override` key is read by the server at startup via a minimal read-only peek at the SQLite config table before opening the primary connection. Changes take effect on the next process restart, and the UI surfaces a restart-required banner when a pending override is detected. To apply a `data_directory_override`, restart the lit-ledger server process (e.g. `systemctl restart lit-ledger`, `docker compose restart`, or re-run the binary). See the Settings page for the full list of persisted config keys.

## Docker app data (named volume)

The `docker/docker-compose.yml` stack stores the lit-ledger app's data (the SQLite database) in the `app-data` Docker named volume, mounted at `/app/data`. Docker seeds the fresh volume from the image's `/app/data` directory, which is owned by the non-root `appuser`, so the volume is writable with no host-permission setup. A `docker compose down` _without_ `-v` preserves it across restarts.

Pre-release users upgrading from an older compose that bind-mounted the host `./data` directory at `/app/data` should copy their existing database into the named volume once, from the repository root:

```sh
docker run --rm -v lit-ledger_app-data:/app/data -v "$PWD/data":/legacy:ro \
  alpine sh -c 'cp -av /legacy/lit-ledger.db* /app/data/'
```
