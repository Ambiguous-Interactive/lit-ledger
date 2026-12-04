# Session 329 · Use the SQLite driver's documented libc pairing

Main at `796090b4d17ab28e1fe2db59f80225a88b6241be` passed all 35 CI jobs.
The GitHub connector reported zero open PRs. The signed main commit from
GitHub matched the local tree and was restored to the local tracking ref.
[Starting CI gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47390308772/job/145245371134)

SQLite 1.64.0 is the current release. Its manifest requires libc 1.80.1,
but Go selected 1.82.14 because the application declared it. The
backend reliability check now compares the driver's manifest with Go's
selected version. It runs in the existing job, so the workflow has no
additional CI jobs. [SQLite documentation](https://pkg.go.dev/modernc.org/sqlite@v1.64.0#hdr-Fragile_modernc_org_libc_dependency) · [Issue #354](https://github.com/Ambiguous-Interactive/lit-ledger/issues/354)

## Before and after

In a disposable archive of the starting revision, copy in the updated
`scripts/go-mod-version.test.sh` and run it. It exited 1 and reported that
SQLite required `v1.80.1` while the build selected `v1.82.14`. Copy in the
updated `go.mod` and `go.sum` and run the same check. It passed and
`go list -m modernc.org/sqlite modernc.org/libc` reported `v1.64.0` and
`v1.80.1`. The check also accepted an explicit replacement with the same
official module and version. It rejected a local replacement and a graph
with an unresolved transitive override. The database, Calibre, and backup packages passed on both
revisions with the same Go version, test seed, and build tags.

```sh
bash scripts/go-mod-version.test.sh
go mod verify
CGO_ENABLED=0 go test -tags fts5 -count=1 -shuffle=31415 ./internal/db ./internal/calibre ./internal/backup
make check-vuln
```

On Linux ARM64, a disposable catalog created with the previous pairing
reopened with the documented pairing, accepted eight concurrent inserts,
and remained readable by the previous pairing. FTS returned nine records
after the writes and one after restoring the original hot backup with
libc 1.80.1. Each step returned `ok` for `PRAGMA integrity_check`. The
compatibility probe cross-compiled for Linux, macOS, and Windows on
AMD64 and ARM64. The vulnerability scan reported zero called findings.

A clean `npm update --strict-peer-deps` with Node 26.14.0 and npm 12.2.3
found no new npm package versions and reported zero vulnerabilities.
