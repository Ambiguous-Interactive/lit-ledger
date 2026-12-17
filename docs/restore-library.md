# Recover a SQLite library from backups

Use these steps to recover a Lit Ledger catalog and the files its readers open.
For a drill, use a separate instance with disposable copies mounted at the
recorded server-side paths. Keep the original instance and master backups out
of reach. Before startup, isolate every Calibre, media, backup, and export
path used by saved jobs so schedulers and retention can affect only drill
copies. Block outbound connectors from the drill instance.

## Keep the catalog and files together

| Keep a copy of                 | What it preserves                                                                      |
| ------------------------------ | -------------------------------------------------------------------------------------- |
| Lit Ledger database archive    | Catalog edits, selected cover paths or URLs, library memberships, and reading history. |
| Each Calibre library directory | Calibre's `metadata.db`, book formats, and cover files stored under the library root.  |
| Local uploaded media           | EPUBs uploaded directly to Lit Ledger. Save the effective media root.                  |

For uploaded EPUBs, identify the effective source media root on the running
server. First resolve any relative `DATA_DIR` or `STORAGE_LOCAL_ROOT`
against the server process's working directory. If a saved override applied,
use the `data_dir` from the startup log entry `data_directory_override applied`.
Otherwise use the configured `DATA_DIR`, which defaults to `data` under
the server process’s working directory.

- If `STORAGE_LOCAL_ROOT` is unset, the root is `media` under the effective
  data directory.
- An explicit root under the configured `DATA_DIR` keeps its relative path
  under the effective data directory. For example, `<DATA_DIR>/nested/media`
  becomes `<override>/nested/media` when an override applies.
- An absolute root outside the configured `DATA_DIR` stays at that path.

Record the effective source root with each database archive and media
backup pair.

Pause catalog edits, uploads, and Calibre changes. Wait for active jobs
that can change the catalog or media files to finish. If the library has
published EPUBs, download one as an authorized reader before taking the
backups. Record its library, book, and attachment identity and the known-good
SHA-256 of the download with the backup pair.

**Settings → Backups → Calibre Library Backups** covers one configured
source directory. Check which source the completed snapshot covers and
confirm it includes `metadata.db`.
Back up each additional Calibre source directory at the filesystem level
while Calibre is closed. Then use **Database Backups → Create Backup** and
verify and download the archive. If you have uploaded EPUBs, stop Lit
Ledger before copying the effective local media root so its files stay
consistent with the archived catalog. Save the catalog, Calibre, and media
copies outside the paths being backed up. A selected cover from an external
URL still depends on its host. Retention counts backups with `metadata.db`
and files-only backups separately. A candidate needs its snapshot directory,
a readable copy of its saved metadata database, if applicable, and one
readable listed file when its manifest contains files. Use **Verify** to check the complete file list.
Failed backups with copied files remain available for offline recovery.

## Restore the catalog and files

1. Stop the destination Lit Ledger server and close Calibre. Keep any existing
   destination database and files available for rollback.
2. Set up an empty destination for each Calibre library at the path saved
   in its registration. The recovered catalog uses that
   exact server-side path for downloads and sync. If a running backup
   instance can reach the history and snapshot, select **Restore** on the
   completed backup. **Target Path** defaults to the original source. Set
   it explicitly to the verified empty destination that the recovered
   server sees at the registered path. Leave **Dry run** checked, select
   **Restore metadata database**, clear **Path Pattern Filter**, and select **Preview Restore**.
   Confirm **Files Restored** matches **Total Files** in the expanded backup
   history and there are zero errors. Check **Database Restored** separately
   for `metadata.db`. It should show **Yes**. Select **Run Actual Restore**,
   recheck the target, then select **Restore Now**. Check the actual result
   for the same file count, **Database Restored** set to **Yes**, and zero
   errors. If history is unavailable, an incomplete manifest is reported, or
   either result falls short, copy the saved snapshot contents, including
   `metadata.db` and all book subdirectories, into the empty directory at
   the registered path. If the instance has uploaded EPUBs, copy the
   saved media root into a separate, empty directory. On a shell with
   `cp`, set `media_backup` to the absolute path to the saved media directory
   and `media_restore` to the absolute path to a new directory whose parent
   already exists. Copy the contents of the saved media root into the new root.

   ```sh
   (
     set -eu
     umask 077
     mkdir "$media_restore"
     cp -R "$media_backup/." "$media_restore/"
   )
   ```

   The original relative paths must appear directly under the new root.
   Set `STORAGE_LOCAL_ROOT` to its absolute server-side path outside the
   configured `DATA_DIR` to keep a saved directory override from moving it.
   Make the restored root writable and its files readable by the server account.

3. Extract the database archive into a new, empty directory. On a shell with
   `tar` and `sqlite3`, set `archive` to the download's absolute path and
   `restore_dir` to the absolute path to a new directory whose parent
   already exists. Run the following command.

   ```sh
   (
     set -eu
     umask 077
     mkdir "$restore_dir"
     tar -xzf "$archive" -C "$restore_dir" lit-ledger.db
     result=$(sqlite3 -readonly "$restore_dir/lit-ledger.db" 'PRAGMA integrity_check;')
     if [ "$result" != ok ]; then
       printf '%s\n' "$result" >&2
       exit 1
     fi
   )
   ```

   Continue only if the command succeeds. Keep the extracted database separate
   from the previous database's `-wal` and `-shm` files.

4. Set `DB_PATH` to the absolute server-side path to the extracted
   `lit-ledger.db`, outside the configured `DATA_DIR` so a saved data
   directory override leaves the database path in place. Make the database
   and its directory writable by the server account. For a container, mount
   the restore directory on a writable volume. Before startup, verify that
   the database path, configured data directory, any saved data directory
   override, and local media root resolve to the intended storage. A saved
   override can move the default media root with it. Restrict HTTP access
   to operators before starting the server. If an override is saved, check
   the paths in the `data_directory_override applied` log entry. If the
   paths differ, the override fails to apply, or first-run setup appears,
   stop the server and check its mounts and configuration before proceeding.
5. The database restores memberships and sessions as of the backup. Sign in
   through the corresponding OIDC provider or use a restored session that
   is still valid. If ordinary sign-in is unavailable, use the [emergency
   recovery runbook](runbooks/emergency-recovery.md) from the server host.
   Reapply all access changes made after the backup, including account,
   membership, and invitation changes.
   Signing out revokes only the session used to sign out. The credential
   owner revokes a device credential through **Reading devices**. Keep HTTP
   access operator-only until all access changes are reapplied and affected
   sessions and device credentials are confirmed invalid.
6. As a library reader, open a book with a curated title, series, and cover,
   download a Calibre copy, and find a manually cataloged book. If the
   catalog has uploaded EPUBs, download the attachment recorded before
   backup and compare its SHA-256 with the recorded checksum. For older
   backups without a recorded sample, choose a published attachment and
   compare it with a trusted saved copy or checksum if available. Otherwise,
   open the downloaded EPUB and record that verification covered opening
   that attachment. If an authenticated non-admin test account with no
   access to the recovered library is available, confirm the same download
   returns HTTP 404 for that account. Sync each restored Calibre source and
   repeat those checks.
   Reopen HTTP access to readers only after applying the access changes
   and confirming the reader checks.

## Rebuild with a Calibre snapshot alone

If the Lit Ledger database is unavailable, start with a fresh catalog. Register
the restored Calibre directory and sync it. The import reads the title and series
from `metadata.db`, presents the source cover, and makes the source ebook files
available. Reapply title, series, and cover selections made in Lit Ledger and
recreate records for books that were cataloged only in Lit Ledger.
