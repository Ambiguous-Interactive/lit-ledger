---
name: "static-analysis-gates-supply-chain"
description: "Supply-chain CI gates — the dependency license policy (go-licenses + npm production closure, allowlist and exception rules, copyleft handling) and the gitleaks secret scan (allowlists, history scan, planted-key tests)"
metadata:
  trigger: "license gate, check-licenses, go-licenses, license-policy.json, copyleft, GPL, MPL, npm sbom, secret scan, scan-secrets, gitleaks, allowlists, leaked credential, persist-credentials"
  category: "core"
---

# Skill: Static Analysis Gates — Supply Chain

Parent skill: [static-analysis-gates](SKILL.md)

**Trigger**: Adding a dependency, triaging a license-gate or secret-scan
CI failure, or writing an allowlist entry.

---

## Dependency licenses (`make check-licenses`)

The `License Check` CI job fails when a shipped artifact depends on a
package whose license `scripts/license-policy.json` does not allow. It
reports Go modules in `./cmd/server` and `./cmd/supervisor` for every
release target with go-licenses (pinned by commit, cached in
`.cache/tools`), and the production npm closure of every workspace with
`npm ls --omit=dev --package-lock-only`. Use the npm version pinned in
`packageManager`; older npm rejects the lockfile.

- Do not use `npm sbom --omit dev`: it drops any package that some
  workspace lists as a devDependency, so react vanished from web's closure.
- Do not use go-licenses `--ignore`: it matches by string prefix.
- A package whose code ships in a bundle belongs in `dependencies`, even
  when only the bundler reads it (tailwindcss's CSS ships in `web/dist`).
- A package outside the allowlist needs an exception for one artifact
  with a written reason. An exception that matches nothing fails the gate.
- The validator rejects copyleft ids on the allowlist. MPL-2.0 is the one
  weak-copyleft license allowed, and only with its written condition.

## Secrets (`make scan-secrets`)

The `Secret Scan` CI job runs gitleaks (pinned in
`scripts/tools/registry.json`) with `.gitleaks.toml` over a
`git archive HEAD` export and over the commits the event adds. The public
repo starts from an export, and later PR refs are public, so both matter.

- A finding is a credential until shown otherwise. Remove it and rotate
  it. A pushed secret stays in the branch history, so rewrite the branch.
- A test fixture gets an `[[allowlists]]` entry with a reason that names
  one rule, one path and one exact value under `condition = "AND"`. The
  tests reject broader entries and fail when an entry matches nothing.
- Inline allow comments are ignored, and a `.gitleaksignore` stops the
  scan. Both would skip a finding without a reason.
- The commit scan reads merge commits, octopus merges included, and binary
  diffs (`git log --text --diff-merges=first-parent`). It fails if git
  cannot resolve the range, as with a shallow checkout.
- The CI job checks out with `persist-credentials: false`: the scan reads
  local history only.
- gitleaks skips binary-looking files (SQLite, `.epub`), symlinks and its
  default allowlist's paths in the tree scan, and with `--dir`, files it
  cannot read. #396 tracks failing on those.
- Build planted keys at runtime in tests, as `scripts/scan-secrets.test.mjs`
  does, so the repo never holds a literal the scanner flags.
