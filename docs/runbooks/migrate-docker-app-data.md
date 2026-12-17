# Move legacy Docker data into the Compose volume

Use this procedure if the old deployment mounted the host's `./data`
directory at `/app/data` and the new Compose deployment uses the
`app-data` volume. Copy the whole data directory so the SQLite catalog,
its sidecars, and uploaded media move together.

1. Check the old server's effective data directory, SQLite path, and media
   configuration against its actual mounts. Inspect the startup log for a
   `data_directory_override applied` entry. For a Docker container, run
   `docker inspect --format '{{json .Mounts}}' OLD_CONTAINER` with its name
   or ID. Confirm the bind source is the intended host directory,
   `/app/data/lit-ledger.db` and any `-wal` and `-shm` sidecars are directly
   in that tree, and the default local media root is `/app/data/media`.
   Check that no separate mount or symlink redirects any of these paths.
   If there is a saved data directory override, a custom database or media
   path, external storage, or a symlink in the copied tree, use the
   [SQLite recovery guide](../restore-library.md).
2. Stop the old server, any existing destination server, and every other
   process that can write to the source tree. This includes Calibre and its
   supervisor if the Calibre host store is nested under `./data`. Keep the
   source idle and make a separate backup of the whole tree. Keep both
   the source and backup for recovery.

   The copy includes a nested host store such as `./data/calibre-config`.
   Keep Calibre pointed at its original host store and preserve separately
   mounted Calibre libraries at their registered paths.

3. Run the command below from the repository root. Set `legacy_dir` to the
   physical absolute path of the bind source from step 1. Keep your backup and the
   directory selected by `archive_dir` outside that tree. Allow space for a
   full uncompressed copy, including any nested Calibre files, on both
   the archive filesystem and the destination volume.

   The host needs GNU tar. The command uses `gtar` when available and
   otherwise checks `tar`. If your host account cannot read the source,
   replace the body of `legacy_read` with `sudo "$@"` so only the source
   inspection and archive read run with elevated privileges.

   ```sh
   (
     set -eu
     umask 077
     unset TAR_OPTIONS
     legacy_dir="$PWD/data"
     archive_dir="${TMPDIR:-/tmp}"

     legacy_read() { "$@"; }
     destination() { docker compose -f docker/docker-compose.yml "$@"; }

     if command -v gtar >/dev/null 2>&1; then
       tar_bin=$(command -v gtar)
     else
       tar_bin=$(command -v tar)
     fi
     tar_version=$("$tar_bin" --version)
     case "$tar_version" in
       *'GNU tar'*) ;;
       *) printf '%s\n' 'GNU tar is required.' >&2; exit 1 ;;
     esac

     physical_legacy_dir=$(legacy_read sh -c 'CDPATH= cd -P "$1" && pwd -P' sh "$legacy_dir")
     if [ "$legacy_dir" != "$physical_legacy_dir" ]; then
       printf '%s\n' 'Use the physical absolute path of the inspected legacy bind source.' >&2
       exit 1
     fi
     archive_dir=$(CDPATH= cd -P "$archive_dir" && pwd -P)
     case "$archive_dir/" in
       "${legacy_dir%/}/"*) printf '%s\n' 'Choose an archive directory outside the legacy tree.' >&2; exit 1 ;;
     esac

     links=$(legacy_read find "$legacy_dir/." -type l -print)
     if [ -n "$links" ]; then
       printf '%s\n' 'The legacy tree contains symlinks. Use the SQLite recovery guide.' "$links" >&2
       exit 1
     fi
     if ! legacy_read test -f "$legacy_dir/lit-ledger.db" ||
        ! legacy_read test -s "$legacy_dir/lit-ledger.db"; then
       printf '%s\n' 'The legacy directory must contain a nonempty lit-ledger.db.' >&2
       exit 1
     fi

     work=$(mktemp -d "$archive_dir/lit-ledger-app-data.XXXXXXXX")
     archive="$work/app-data.tar"
     marker=".lit-ledger-complete-${work##*/}"
     trap 'rm -f "$archive" "$work/$marker"; rmdir "$work"' EXIT
     if legacy_read test -e "$legacy_dir/$marker"; then
       printf '%s\n' 'The transfer marker collides with a legacy file. Retry the command.' >&2
       exit 1
     fi
     printf '%s\n' "$marker" > "$work/$marker"
     legacy_read "$tar_bin" --mode='u+rwX,go-rwx' -cf - \
       -C "$legacy_dir" . -C "$work" "$marker" > "$archive"
     destination run --build --rm --no-deps -T \
       --entrypoint sh lit-ledger -ec '
         entry=$(find /app/data -mindepth 1 -maxdepth 1 -print -quit)
         if [ -n "$entry" ]; then
           printf "%s\n" "The destination volume already contains data." >&2
           exit 1
         fi
         umask 077
         tar -xokf - --no-same-permissions -C /app/data
         completion="/app/data/$1"
         if ! printf "%s\n" "$1" | cmp -s - "$completion"; then
           printf "%s\n" "The app-data transfer ended before its completion marker." >&2
           exit 1
         fi
         test -s /app/data/lit-ledger.db
         rm "$completion"
       ' sh "$marker" < "$archive"
   )
   ```

   The host operator owns the archive. GNU tar gives the destination
   application account write access to copied files and directories in the
   archive headers. The temporary container extracts into the destination
   volume as that account and checks the final archive member before
   reporting success. The source files and directories keep their original
   permissions.

4. Start the destination with the same Compose files and project options
   used for the copy. Confirm that your library appears. If the catalog has
   uploaded EPUBs, confirm that an authorized reader can open a known
   uploaded EPUB. Keep the legacy backup until these checks pass.

## Retry into a new volume

If the destination already contains data or a copy fails, leave the
destination stopped and preserve that volume. If the raw source remains
available, retry into a separate unused named volume. If you need to restore
from backups or reconcile catalogs, use the
[SQLite recovery guide](../restore-library.md).

Use `docker volume ls` to check that your retry volume name is unused.
For example, save `docker/app-data-retry.compose.yml` with this content.

```yaml
volumes:
  app-data:
    name: lit-ledger-app-data-retry
```

Repeat the copy command with the following `destination` function.

```sh
destination() {
  docker compose -f docker/docker-compose.yml -f docker/app-data-retry.compose.yml "$@"
}
```

After the copy succeeds, start the service with the same override.

```sh
docker compose -f docker/docker-compose.yml -f docker/app-data-retry.compose.yml up -d
```

Keep the override file and include both `-f` options on future Compose
operations so they continue to use the migrated volume. If you set a
custom project name, keep that same option on every command.
