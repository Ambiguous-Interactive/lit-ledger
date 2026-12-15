# Session 351 · O4: change the Go module path and bundle id to their permanent values

Item: O4 (#369). Tracker: #360. Main at `5b8b4a9d` was green (CI run
49496236901).

## What changed

The Go module is now
`github.com/Ambiguous-Interactive/lit-ledger` (previously the module
named the wallstop org), and the mobile bundle id and Android package
are `io.litledger.app` (previously under the retired studios prefix).
The
URL scheme stays `litledger`. The org's exact case follows
`github.com/Azure/...` and `github.com/DataDog/...`; the owner decided
this on 2026-12-04 before the first public release, because changing the
ids after release breaks every importer and every installed app.

The rename touched 534 files: the `go.mod` module directive, every Go
import (mechanical sed, then `gofmt -w` because the longer path changes
import-column alignment), the `.golangci.yml` and `.errcheck-excludes`
type-exclusion patterns, the runbook doc URLs the backend serves in
dependency remediations (`internal/api/deps.go`) and their web-test
assertions, `apps/mobile/app.json`, the Maestro sign-in flow's `appId`,
`llms.txt`, `.llm/context.md`, the ruleset-script fixtures in
`scripts/apply-rulesets.test.sh`, and the historical notes that named the
old ids. `.goreleaser.yml` and `docker/` carry no module reference
(checked). The tracked root `supervisor` binary still embeds the
retired path: rebuilding it trips the secret-scan gate on opaque byte
strings inside the artifact, and the binary-cleanup item (O5, #370)
untracks it next. The contract test skips binaries — they are
regenerated from source, not edited.

The guard is
`internal/contracts/permanent_identifiers_contract_test.go`: it scans
every tracked file (via `git ls-files`, NUL-byte binary detection) and
fails on the retired identifiers anywhere outside `CHANGELOG.md`, whose
entries must keep naming the ids past releases shipped with. It also
asserts the exact new ids: `go.mod`'s module directive and
`apps/mobile/app.json`'s `bundleIdentifier`, `package`, and scheme.

## Evidence

| Check                                  | Before                                                       | After                                                                                    |
| -------------------------------------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------------------- |
| Retired-id references in tracked files | 1167 lines @ `5b8b4a9d` (contract test failure listing them) | 0 outside `CHANGELOG.md` (`git grep` matches only `CHANGELOG.md:2`); the tracked `supervisor` build artifact still embeds the retired path and is untracked by O5 (#370) next |
| `go build ./...`                       | —                                                            | OK, module `github.com/Ambiguous-Interactive/lit-ledger`                                 |
| `make test-backend`                    | —                                                            | 38 packages `ok`, 0 FAIL                                                                 |
| Mobile tests                           | —                                                            | `test:mobile` 92/92; unused-exports and bundle checks pass                               |
| Web tests                              | —                                                            | 190 files, 1670 tests pass                                                               |
| `make test-apply-rulesets`             | —                                                            | 36/36                                                                                    |
| `make lint-backend`                    | —                                                            | gofmt, goimports, vet, staticcheck, golangci-lint: 0 issues (47 packages)                |

The contract test was written first and watched to fail with 1167
problems (old module path across imports, configs, runbook URLs,
fixtures; old bundle id in `app.json`, Maestro, the ADR; `go.mod` and
`app.json` still declaring the retired ids), then passed after the
rename.

## Notes

- The first CI run on this branch failed three gates. gofmt flagged this
  test file because it was untracked when the bulk `gofmt -w` ran, and
  tracked-file checks skip untracked files. The contract test flagged
  this note because it spelled out the retired identifiers it documents
  — the contract applies to its own session note. The secret scan
  flagged the rebuilt `supervisor` artifact, which is why the rebuild
  was dropped (see above). All three are fixed in this revision.
- A `make lint-backend` run failed gofmt on one untouched file because
  that command lacked the pinned-toolchain prefix, so the container's
  go1.26 gofmt ran instead of go1.27; the pinned prefix passes. This is
  the GOAL.md devcontainer-setup caveat in the wild.
- gosec G204 on the contract test's `exec.Command("git", ...)` carries
  an inline rationale per the repo's suppression convention; the
  test-only contract in `internal/testutil` documents the pattern.
