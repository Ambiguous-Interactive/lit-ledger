---
name: "cross-platform-tools"
description: "Workflow lint tools (yamllint, actionlint) are resolved hermetically via tool-dispatch — never pip install / go install ad-hoc"
metadata:
  trigger: "yamllint, actionlint, tool-dispatch, make doctor, npm run doctor, preflight:tools, scripts/tools, .cache/tools, registry.json, yamllint not found, actionlint not found, workflow lint failed, command not found yamllint, command not found actionlint"
  category: "core"
---

# Skill: Cross-Platform Tools

**Trigger**: A workflow lint failure says "yamllint not found", "actionlint not found", or similar PATH-resolution diagnostics; you are adding a new version-pinned developer tool; you are debugging cross-platform tool resolution on Windows/macOS/Linux.

**Audience**: Any contributor who touches `.github/workflows/*`, `.yamllint`, `scripts/check-workflows.sh`, or who hits a hook-time / CI-time workflow lint failure that names a missing CLI tool.

---

## What `tool-dispatch` Owns

Workflow lint tools (`yamllint`, `actionlint`) and other version-pinned binaries are resolved through `scripts/tools/tool-dispatch.{sh,ps1}` driven by `scripts/tools/registry.json`. The dispatcher:

- Downloads checksum-verified release binaries to a repo-local cache (`.cache/tools/<tool>/<version>/<os>_<arch>/`) for tools registered as `kind: github-binary` (currently `actionlint` and `gitleaks`).
- Invokes Python modules directly via `<python> -m <module>` for tools registered as `kind: python-module` (currently `yamllint`), bypassing PATH-based discovery — the root cause of the original Windows hook failure where pip reported "Requirement already satisfied" yet `command -v yamllint` failed because the user-base `Scripts/` directory was not on PATH.
- Verifies SHA256 against the registry on every download; exits non-zero with a structured diagnostic on mismatch.
- Replaces the cached binary via `mv -f` from a staging directory. The publish is fully atomic on POSIX (rename(2) on the same mount); on Windows it resolves to a delete-then-rename which is atomic provided no other handle holds the destination open — the small remaining race window only matters under highly concurrent hook invocations, which we accept.

The dispatcher uses the bash implementation by default on POSIX. On Windows shell hosts (Git Bash/MSYS/MINGW/Cygwin), it delegates to `tool-dispatch.ps1` when a usable `pwsh` runtime exists and falls back to bash when it does not.

---

## Recovery Path When Workflow Lint Fails

When a workflow lint failure says "yamllint not found", "actionlint not found", or similar:

1. **Run `make doctor`** (or `npm run doctor`). This warms tool-dispatch and runs every preflight dependency check end-to-end. It auto-recovers missing pinned tools by downloading and caching them on the fly.
2. **If `make doctor` fails**, inspect `scripts/tools/registry.json` for the pinned versions of every registered tool and the per-platform SHA256 checksums; install manually per the script's diagnostic guidance (which prints the pinned recovery commands).
3. **Never `pip install` or `go install` ad-hoc.** Always let `tool-dispatch` own version pinning so every developer/CI run sees the same binary. The pinned `go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12` and `python3 -m pip install --user yamllint==1.38.0` literals remain in the codebase as the documented one-shot manual recovery for environments where `tool-dispatch` itself fails (no `curl`, no `python`, sandbox restrictions on `.cache/tools/`), but **the dispatcher is always the first move**.

`npm run preflight:tools` is the lighter-weight equivalent: it runs only `bash scripts/tools/tool-dispatch.sh warm actionlint yamllint` (no other preflight dependency checks), useful when you only need to prime the cache without re-running everything `doctor` covers.

---

## When `tool-dispatch` Runs Automatically

The dispatcher is invoked transparently as part of multiple agent-facing surfaces, so most contributors never need to invoke it directly:

- `make check-workflow-lint-deps` (the workflow lint dependency preflight) calls `bash scripts/tools/tool-dispatch.sh warm actionlint yamllint` before any lint runs.
- `scripts/stage-safe.sh` (executed by `npm run stage:safe`) warms the cache when a workflow path is detected in the staging arg set, before invoking `npm run preflight:all-early`.
- `npm run preflight:all-early` reaches `make check-workflow-lint-deps` through the agent-workflow preflight, so agents who follow `validate-before-commit` warm the cache automatically before staging.
- CI's `lint-workflows` job runs `bash scripts/tools/tool-dispatch.sh warm actionlint yamllint` as the first step after checkout.
- The `pre-commit` hook's workflow lint pass delegates to `make lint-workflows`, whose dependency preflight routes through the same dispatcher.

This shifts the entire failure category of "missing yamllint/actionlint at commit time" left of `git commit`.

---

## Adding a New Pinned Tool

When introducing a new version-pinned developer tool:

1. Add an entry to `scripts/tools/registry.json` with `kind: github-binary` (and `repo`/`asset_template`/`archive_kind_per_os`/`binary_name_per_os`/`checksums`) OR `kind: python-module` (with `module` + `package`).
2. For `github-binary`, populate `checksums.<os>_<arch>` for every supported platform tuple — the dispatcher hard-fails with exit 4 on a missing checksum entry. When a project spells an arch differently in its asset names, map the dispatcher's key to that spelling in `asset_arch` (gitleaks: `"amd64": "x64"`, `"386": "x32"`). The cache path and checksum keys keep the dispatcher's names.
3. Run `make lint-tool-registry`. The Go validator under `cmd/check-tool-registry/` walks every entry and fails on: malformed `repo` field, `asset_template` missing the `${version}` / `${os}` / `${arch}` placeholders, `archive_kind_per_os` / `binary_name_per_os` missing any of linux/darwin/windows, a Windows binary name that does not end in `.exe`, a `checksums` key that is not `<os>_<arch>` with both halves lowercase, a checksum value that is not 64 lowercase hex chars (SHA256), or a `python-module` `package` field that is not pinned in the `<name>==<version>` form whose `<name>` matches the registry key. This validator runs in `make agent-workflow-checks`, not default hooks or `preflight:all-early`.
4. Decide whether the tool should be a member of the default warm-set (`make doctor` / `npm run preflight:tools` arg list) — if it gates pre-commit, yes; if it is only needed by an opt-in subcommand, leave it out of the default set so cold cache warms stay fast.
5. If the tool is used by CI as well, add `bash scripts/tools/tool-dispatch.sh warm <tool>` to the relevant workflow job before its first invocation.
6. Update this skill's "What `tool-dispatch` Owns" list above.

---

## Cache Hygiene

- `.cache/tools/` is repo-local (gitignored) and persists across runs. Clearing it (`rm -rf .cache/tools`) is always safe — the next `make doctor` / `npm run preflight:tools` rebuilds from registry pins.
- Per-tool subdirectories are namespaced by tool name + version + os*arch (`.cache/tools/<tool>/<version>/<os>*<arch>/`) so a version bump never clobbers the older cached binary; you can `rm -rf` a single tool dir without affecting others.
- The dispatcher's `mv -f` publish from staging onto the cache path is atomic on POSIX and near-atomic on Windows (delete + rename when the destination is not held open). In practice no concurrent agent has been observed reading the file during the rename window, but a build script that intentionally holds the binary open could collide on Windows. Staging files live under `.cache/tools/.staging/<tool>.XXXXXXXX/` and are cleaned via `trap ... EXIT`.

---

## Related

- [validate-before-commit](../validate-before-commit/SKILL.md) — the broader pre-commit / pre-push validation workflow that wires tool-dispatch into agent preflight.
- [ci-single-gate](../ci-single-gate/SKILL.md) — the CI workflow lint job that uses tool-dispatch to keep workflow lint hermetic across runners.
- `scripts/tools/registry.json` — the source of truth for tool pins and per-platform checksums.
- `scripts/actionlint-install-contracts.test.sh` — contract enforcing that pinned `go install` / `pip install` literals stay in the documented fallback locations.
