# Session 192: Dependency image mirror contract

## Objective

Close the recurring dependency-image drift described by issue #128 so a
Calibre/Ollama bump has one canonical source and a deterministic refresh path.

## Changes

- Added `cmd/generate-dep-image-tags`, a Go `-write`/`-check` generator whose
  source values are the supervisor's canonical image constants.
- Added the `make generate-dep-image-tags` and
  `make lint-dep-image-tags-mirror` targets.
- Registered the mirror in `scripts/mirror-contracts.json`, the full agent
  workflow gate, and `scripts/preflight-agent-contracts.sh`.
- Added generator unit tests and kept all governed anchors synchronized.
- Updated `PLAN.md` to record issue #128 as completed.

## Verification

- `go test ./cmd/generate-dep-image-tags ./internal/supervisor`
- `make generate-dep-image-tags`
- `make lint-dep-image-tags-mirror`
- `bash scripts/mirror-contracts.test.sh`
- `bash scripts/preflight-agent-contracts.test.sh`
