# Recover a SQLite library from backups

Use these steps to recover a Lit Ledger catalog and the files its readers open.
For a drill, use a separate instance with disposable copies mounted at the
recorded server-side paths. Keep the original instance and master backups out
of reach. Before startup, isolate every Calibre, media, backup, and export
path used by saved jobs so schedulers and retention can affect only drill
copies. Block outbound connectors from the drill instance.

## Keep the catalog and files together

| Keep a copy of                 | What it preserves                                                                               |
| ------------------------------ | ----------------------------------------------------------------------------------------------- |
| Lit Ledger database archive    | Catalog edits, selected cover paths or URLs, library memberships, and reading history.          |
| Each Calibre library directory | Calibre's `metadata.db`, book formats, and cover files stored under the library root.           |
| Local uploaded media           | EPUBs uploaded directly to Lit Ledger. Save `STORAGE_LOCAL_ROOT` (normally `<DATA_DIR>/media`). |

Pause catalog edits, uploads, and Calibre changes, and wait for active sync
and import jobs to finish before taking the copies. **Settings → Backups →
Calibre Library Backups** covers one configured source directory. Check which
source the completed snapshot covers and confirm it includes `metadata.db`.
Back up each additional Calibre source directory at the filesystem level
while Calibre is closed. Then use **Database Backups → Create Backup** and
verify and download the archive. Save it alongside the Calibre and media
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
   the registered path. Restore uploaded EPUBs to the configured local
   media directory with their original relative paths.
3. Extract the database archive into a new, empty directory. On a shell with
   `tar` and `sqlite3`, set `archive` to the download's absolute path and
   `restore_dir` to a new directory whose parent already exists. Run the
   following command.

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
   download a Calibre copy, open an uploaded EPUB if present, and find a
   manually cataloged book. Sync each restored Calibre source and repeat
   those checks. Reopen HTTP access to readers only after applying the access
   changes and confirming the reader checks.

## Rebuild with a Calibre snapshot alone

If the Lit Ledger database is unavailable, start with a fresh catalog. Register
the restored Calibre directory and sync it. The import reads the title and series
from `metadata.db`, presents the source cover, and makes the source ebook files
available. Reapply title, series, and cover selections made in Lit Ledger and
recreate records for books that were cataloged only in Lit Ledger.
