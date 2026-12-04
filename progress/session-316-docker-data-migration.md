# Session 316 · Preserve app data during Docker upgrades

The branch started at `41a4b094acc50907711fa6fb5338d0cbb61ed972`.
GitHub confirmed that revision was main and all 35 required checks passed.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47237062881/job/144722065740)

## Reproduce the upgrade

Run the legacy bind-mount migration with an offline SQLite catalog that has
a committed row in its WAL and a published EPUB under the media directory.
Keep a second fixture that represents a destination volume with an existing
catalog.

The previous README used `cp -av /legacy/lit-ledger.db* /app/data/`. On the
fixture it replaced the initialized destination's catalog and omitted the
published EPUB. The current README points to the
[migration runbook](../docs/runbooks/migrate-docker-app-data.md). The new
procedure archives the full source first and copies it into an empty
destination using the application account in the destination Compose service.

The exact documented shell command passed a local replay. A Docker command
adapter verified the service and flags and ran the payload with Alpine
BusyBox 1.37.0 against disposable directories. The restored SQLite catalog
passed `PRAGMA integrity_check` and returned the WAL-backed row. The restored
EPUB and a hidden fixture file matched their source bytes. The command
refused a populated destination and preserved its existing catalog. It also
refused a source directory without a database. The workspace has no Docker
daemon, so the local replay exercised the archive and extraction path through
the adapter.

Docker Compose v5.8.1 resolved both the default project and a custom
project name to the service's `app-data` volume at `/app/data`. A separate
archive with a foreign numeric owner and group restored a SQLite file
owned by the extracting account.

The first BusyBox extraction also reproduced a legacy permissions problem.
A nested directory with mode `0500` prevented the application account from
creating the files it needed while restoring. GNU tar's
`--mode='u+rwX,go-rwx'` archives the destination modes, giving the restored
directory mode `0700` and the SQLite file mode `0600`. The application
account could write the restored files, and the source permissions stayed
unchanged. The runbook also rejects source symlinks before creating an
archive, keeps the archive outside the source, and documents a retry volume
that preserves an occupied or partial destination. Exact shell-block
replays rejected nested media and SQLite sidecar symlinks and an archive
directory inside the source. They exited before invoking Docker. The
documented Compose override resolved to the fresh volume name. The retry
replay recovered the same catalog and EPUB in the alternate destination
and preserved the partial fixture.

BusyBox tar also returned success on an input stream that ended immediately
after an entire database entry, before the uploaded media. The revised
command validates a unique final archive member so that case fails even if
the earlier database is present. It clears inherited `TAR_OPTIONS` so host
archive exclusions cannot remove part of the source tree. The exact
command rejected a stream cut off immediately after the database and
preserved the EPUB in a full replay with an inherited media exclusion.

[Docker Compose run](https://docs.docker.com/reference/cli/docker/compose/run/) ·
[SQLite WAL persistence](https://sqlite.org/wal.html)

## Dependency checks

The registry still showed npm 12.2.3, Expo 58.1.1, and enhanced-resolve
5.27.2 as the current stable releases. The latest published TypeScript ESLint
peer range still ends below TypeScript 6.1. A clean strict npm refresh
selected the same 1,000 package-version pairs and passed audit. The Go
module update inventory matched the previous verified session. GitHub
reported both earlier Dependabot proposals closed.
