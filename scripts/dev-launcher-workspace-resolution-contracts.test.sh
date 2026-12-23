#!/usr/bin/env bash
# =============================================================================
# dev-launcher-workspace-resolution-contracts.test.sh
#
# Locks in Layer 2 of plan/it-looks-like-running-generic-metcalfe.md: BOTH
# launchers (scripts/dev.sh and scripts/dev.ps1) must define the workspace-
# resolution probe / heal / diagnostic triad introduced in Stage 2, wire the
# probe into the main flow AFTER install_frontend_deps and BEFORE
# build_backend, gate the heal behind a one-shot sentinel
# (LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED), delegate the node_modules nuke to
# scripts/clean-node-modules.{sh,ps1}, and reinstall via the canonical
# `npm install --workspaces --include-workspace-root --include=dev
#  --include=optional` form.
#
# Failure mode this prevents: silent regression to `await import(...)` in the
# probe (which loads the .ts module body and breaks on node 20 without TS
# stripping), the heal spawning a child pwsh (~500ms overhead + extra PID),
# the diagnostic dropping the remediation pointer to the recovery script or
# the troubleshooting skill, or the probe call site drifting OUT of the
# install->probe->build ordering and back into a position where Vite can
# silently boot against broken workspace junctions.
#
# Modeled on scripts/npmrc-workspace-contracts.test.sh + the ordering check
# pattern used by scripts/dev.ps1.test.ps1's
# Test-DevPs1BuildBackendPrecedesHealthWait.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

contract_init "dev launcher workspace resolution contracts"

# `LIT_LEDGER_DEV_SH_OVERRIDE` / `LIT_LEDGER_DEV_PS1_OVERRIDE` let the test
# harness redirect the contract scan to a temp copy of dev.sh / dev.ps1 so
# negative-case verification (sabotage a known invariant, run the contract,
# expect non-zero) can run without mutating the real source files. The
# defaults point at the canonical paths so normal invocation is unchanged.
DEV_SH="${LIT_LEDGER_DEV_SH_OVERRIDE:-$REPO_ROOT/scripts/dev.sh}"
DEV_PS1="${LIT_LEDGER_DEV_PS1_OVERRIDE:-$REPO_ROOT/scripts/dev.ps1}"

contract_assert_file_exists "$DEV_SH" "scripts/dev.sh must exist (Layer 2 host of verify_workspace_packages)"
contract_assert_file_exists "$DEV_PS1" "scripts/dev.ps1 must exist (Layer 2 host of Test-WorkspaceResolution)"

# ---------------------------------------------------------------------------
# Function-body extraction helpers.
#
# Several invariants are body-scoped: e.g. "the probe function MUST use
# import.meta.resolve(" must hold over the verify_workspace_packages /
# Test-WorkspaceResolution BODY, not over the whole file. A whole-file
# grep would be satisfied by a stray comment containing
# "import.meta.resolve" even after the actual probe code was deleted.
# Likewise, the absence check for `await import(` would trip on a future
# documentation comment that explains WHY the probe avoids await import.
#
# extract_bash_function_body  <name> <file>  -> body lines on stdout
# extract_ps1_function_body   <name> <file>  -> body lines on stdout
#
# Both use brace-depth tracking to capture intact bodies regardless of
# whether the `{` lives on the function signature line or a later one,
# and regardless of whether the body uses one-liner or multi-line form.
# Both BEGIN-initialize their state vars so a missing function name
# yields an empty body (caller writes empty -> grep is a no-op against
# the temp file, the existence assertion above is the source of truth).
#
# Bodies are written into temp files so the existing assert_*_in_file
# helpers can run against them without modification. Temp files are
# trapped for cleanup on exit so a contract failure mid-suite never
# leaks artifacts into $TMPDIR.
# ---------------------------------------------------------------------------

if ! contract_assign_temp_dir \
    CONTRACT_TMP_DIR \
    "dev launcher workspace resolution temp dir must be creatable" \
    "$0" \
    "tempdir" \
    "${TMPDIR:-/tmp}/wsres-contracts-XXXXXX"; then
    contract_finish
fi
trap 'rm -rf -- "$CONTRACT_TMP_DIR"' EXIT

extract_bash_function_body() {
    local name="$1"
    local file="$2"
    if [[ ! -f "$file" ]]; then
        return 0
    fi
    # Match a bash function definition of the form `name() {` (possibly
    # with whitespace between `()` and `{`, or `{` on the next line).
    # Capture lines from the definition through the matching `}` at
    # depth 0. Tracks brace depth by counting `{` and `}` chars per line.
    # `name` is concatenated into a regex below, so it is passed via
    # ENVIRON (not `-v`): gawk strips unrecognised backslash escapes from
    # `-v` assignments, which would corrupt a regex operand.
    __CONTRACT_AWK_FN_NAME="$name" awk '
        BEGIN { inside = 0; depth = 0; saw_open = 0; name = ENVIRON["__CONTRACT_AWK_FN_NAME"] }
        inside == 0 {
            # Anchor: start of line, name, (), then optional ws + optional {
            if ($0 ~ ("^" name "\\(\\)[[:space:]]*\\{?[[:space:]]*$")) {
                inside = 1
            }
        }
        inside == 1 {
            print
            n_open = gsub(/\{/, "{", $0)
            depth += n_open
            n_close = gsub(/\}/, "}", $0)
            depth -= n_close
            if (n_open > 0) saw_open = 1
            if (saw_open == 1 && depth == 0) {
                exit
            }
        }
    ' "$file"
}

extract_ps1_function_body() {
    local name="$1"
    local file="$2"
    if [[ ! -f "$file" ]]; then
        return 0
    fi
    # Match `function Name(` or `function Name {` (with or without
    # parameter parentheses). Captures from the signature line through
    # the closing `}` at depth 0.
    # `name` is concatenated into a regex below, so it is passed via
    # ENVIRON (not `-v`): gawk strips unrecognised backslash escapes from
    # `-v` assignments, which would corrupt a regex operand.
    __CONTRACT_AWK_FN_NAME="$name" awk '
        BEGIN { inside = 0; depth = 0; saw_open = 0; name = ENVIRON["__CONTRACT_AWK_FN_NAME"] }
        inside == 0 {
            if ($0 ~ ("function[[:space:]]+" name "([[:space:]]|\\(|\\{)")) {
                inside = 1
            }
        }
        inside == 1 {
            print
            n_open = gsub(/\{/, "{", $0)
            depth += n_open
            n_close = gsub(/\}/, "}", $0)
            depth -= n_close
            if (n_open > 0) saw_open = 1
            if (saw_open == 1 && depth == 0) {
                exit
            }
        }
    ' "$file"
}

# strip_whole_line_comments <file> -> stdout with full-line comments removed.
# Strips lines whose first non-whitespace character is `#` (bash and pwsh
# share the `#` comment sigil). Preserves blank lines so awk line offsets
# elsewhere are unaffected. Inline trailing comments are NOT stripped --
# they would not host an executable `await import('<lit>')` pattern, and
# stripping them naively risks eating shell parameter expansions like
# `${VAR#prefix}` or content inside double-quoted strings.
strip_whole_line_comments() {
    local file="$1"
    if [[ ! -f "$file" ]]; then
        return 0
    fi
    awk '
        {
            line = $0
            tmp = line
            # Trim leading whitespace (spaces and tabs) for the check only.
            sub(/^[ \t]+/, "", tmp)
            if (substr(tmp, 1, 1) == "#") {
                # Replace the line with empty content but keep the
                # newline so line numbers in failure messages map back
                # to the body file faithfully.
                print ""
            } else {
                print line
            }
        }
    ' "$file"
}

# Write each probe-function body into a temp file once so subsequent
# assert_*_in_file calls can scope to the body. Stable filenames make
# any contract failure message attributable. Two variants per function:
# `.body` for presence checks (preserves comments so a contract failure
# message can reference the original line), `.body.code` for absence
# checks (comments stripped so a future doc comment like
# `# don't use await import(...) here` does not trip the contract).
DEV_SH_VERIFY_BODY="$CONTRACT_TMP_DIR/dev.sh.verify_workspace_packages.body"
DEV_SH_VERIFY_BODY_CODE="$CONTRACT_TMP_DIR/dev.sh.verify_workspace_packages.body.code"
DEV_PS1_VERIFY_BODY="$CONTRACT_TMP_DIR/dev.ps1.Test-WorkspaceResolution.body"
DEV_PS1_VERIFY_BODY_CODE="$CONTRACT_TMP_DIR/dev.ps1.Test-WorkspaceResolution.body.code"
extract_bash_function_body "verify_workspace_packages" "$DEV_SH" > "$DEV_SH_VERIFY_BODY"
extract_ps1_function_body "Test-WorkspaceResolution" "$DEV_PS1" > "$DEV_PS1_VERIFY_BODY"
strip_whole_line_comments "$DEV_SH_VERIFY_BODY" > "$DEV_SH_VERIFY_BODY_CODE"
strip_whole_line_comments "$DEV_PS1_VERIFY_BODY" > "$DEV_PS1_VERIFY_BODY_CODE"

# ---------------------------------------------------------------------------
# Universal assertions: each launcher defines the probe/heal/diagnostic triad
# and a small set of shared invariants.
# ---------------------------------------------------------------------------

# Probe function exists on both shells.
assert_pattern_in_file 'verify_workspace_packages\(\)' \
  "dev.sh must define verify_workspace_packages probe function" \
  "$DEV_SH"
assert_pattern_in_file 'function[[:space:]]+Test-WorkspaceResolution' \
  "dev.ps1 must define Test-WorkspaceResolution probe function" \
  "$DEV_PS1"

# Heal function exists on both shells.
assert_pattern_in_file 'heal_workspace_packages\(\)' \
  "dev.sh must define heal_workspace_packages function" \
  "$DEV_SH"
assert_pattern_in_file 'function[[:space:]]+Invoke-WorkspaceHeal' \
  "dev.ps1 must define Invoke-WorkspaceHeal function" \
  "$DEV_PS1"

# Diagnostic function exists on both shells.
assert_pattern_in_file 'workspace_resolution_diagnostic\(\)' \
  "dev.sh must define workspace_resolution_diagnostic function" \
  "$DEV_SH"
assert_pattern_in_file 'function[[:space:]]+Get-WorkspaceResolutionDiagnostic' \
  "dev.ps1 must define Get-WorkspaceResolutionDiagnostic function" \
  "$DEV_PS1"

# Probe MUST use `import.meta.resolve(` -- NOT `await import(`. The latter
# actually executes the module body (api-client's main is a .ts file), which
# requires node 22+ TS stripping and breaks on every other node version.
# import.meta.resolve is the URL-only check Layer 2 explicitly settled on.
#
# These checks scope to the PROBE FUNCTION BODY (extracted into a temp
# file above), NOT the whole file. Scoping prevents two regression
# classes that a file-level grep would miss:
#   1) A future code comment containing `import.meta.resolve` would
#      satisfy the presence check even after the actual probe code was
#      deleted.
#   2) A future doc comment like `// do NOT use await import('@pkg')
#      here, prefer import.meta.resolve` would trip the absence check
#      even though it is documenting the invariant, not violating it.
# Body-scope means we only inspect executable lines under the function
# definition; both regression classes are intrinsically impossible.
# Both presence and absence checks scan the COMMENT-STRIPPED body. A
# whole-file presence grep would let a stray comment containing
# "import.meta.resolve" satisfy the contract even after the actual
# probe call was deleted; a body-only-but-not-comment-stripped grep
# would have the same weakness because both probe functions carry long
# doc comments that mention `import.meta.resolve` to explain WHY the
# probe uses it. Stripping whole-line comments removes that footgun.
assert_fixed_string_in_file 'import.meta.resolve(' \
  "dev.sh probe must use import.meta.resolve(...) (not await import) so the probe never executes the .ts module body" \
  "$DEV_SH_VERIFY_BODY_CODE"
# Match an executable invocation form (`await import('...')` /
# `await import("...")`) -- the string-literal argument is the
# discriminator; only executable code passes a literal package name.
# Scanned against the comment-stripped body so a future doc comment
# explaining "do not use await import(...) here" does not trip.
assert_absent_pattern_in_file "await[[:space:]]+import\\([[:space:]]*[\"']" \
  "dev.sh verify_workspace_packages body must NOT use await import('<pkg>') -- regression would execute api-client's .ts main and break on node <22 / non-TS-strip configs" \
  "$DEV_SH_VERIFY_BODY_CODE"
assert_fixed_string_in_file 'import.meta.resolve(' \
  "dev.ps1 probe must use import.meta.resolve(...) (not await import) so the probe never executes the .ts module body" \
  "$DEV_PS1_VERIFY_BODY_CODE"
assert_absent_pattern_in_file "await[[:space:]]+import\\([[:space:]]*[\"']" \
  "dev.ps1 Test-WorkspaceResolution body must NOT use await import('<pkg>') -- regression would execute api-client's .ts main and break on node <22 / non-TS-strip configs" \
  "$DEV_PS1_VERIFY_BODY_CODE"

# Probe must cover BOTH internal workspace packages. A regression that
# drops one would leave the surviving probe silent on the other's failure.
assert_fixed_string_in_file '@lit-ledger/api-client' \
  "dev.sh probe must assert @lit-ledger/api-client resolves" \
  "$DEV_SH"
assert_fixed_string_in_file '@lit-ledger/domain' \
  "dev.sh probe must assert @lit-ledger/domain resolves" \
  "$DEV_SH"
assert_fixed_string_in_file '@lit-ledger/api-client' \
  "dev.ps1 probe must assert @lit-ledger/api-client resolves" \
  "$DEV_PS1"
assert_fixed_string_in_file '@lit-ledger/domain' \
  "dev.ps1 probe must assert @lit-ledger/domain resolves" \
  "$DEV_PS1"

# Heal MUST set the one-shot sentinel so a recursive failure cannot loop.
# Fixed-string lookup so a quoting tweak that breaks the regex anchor does
# not silently flip this to absent.
assert_fixed_string_in_file 'LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED' \
  "dev.sh heal must set the one-shot sentinel LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED" \
  "$DEV_SH"
assert_fixed_string_in_file 'LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED' \
  "dev.ps1 heal must set the one-shot sentinel LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED" \
  "$DEV_PS1"

# Heal MUST delegate the node_modules nuke to the clean-node-modules helper.
# A regression that inlines `rm -rf node_modules` would diverge the heal
# path from the documented manual recovery path (and skip the rimraf shim
# that handles Windows junctions). Pattern accepts either an explicit
# `bash scripts/...` invocation or a path string passed to `& $cleanScript`.
assert_pattern_in_file 'scripts/clean-node-modules\.sh' \
  "dev.sh heal must invoke scripts/clean-node-modules.sh (not an ad-hoc rm -rf inlined into the heal body)" \
  "$DEV_SH"
assert_pattern_in_file 'scripts/clean-node-modules\.ps1' \
  "dev.ps1 heal must invoke scripts/clean-node-modules.ps1 (not an ad-hoc Remove-Item inlined into the heal body)" \
  "$DEV_PS1"

# Heal MUST reinstall via the canonical npm flag set so the post-heal
# install matches install_frontend_deps. Allow flexible quoting/whitespace
# but pin every flag.
assert_pattern_in_file 'npm install[[:space:]]+--workspaces[[:space:]]+--include-workspace-root[[:space:]]+--include=dev[[:space:]]+--include=optional' \
  "dev.sh heal must reinstall with npm install --workspaces --include-workspace-root --include=dev --include=optional (canonical reinstall form)" \
  "$DEV_SH"
# In dev.ps1 the heal uses Invoke-NpmInRepo with an array of args; accept
# either the literal command line or the array form so the contract is
# robust to PS quoting style.
ps1_install_pattern='install.*--workspaces.*--include-workspace-root.*--include=dev.*--include=optional'
assert_pattern_in_file "$ps1_install_pattern" \
  "dev.ps1 heal must reinstall with --workspaces --include-workspace-root --include=dev --include=optional (canonical reinstall form)" \
  "$DEV_PS1"

# Diagnostic must include a remediation pointer to the clean-node-modules
# helper so an operator hitting the fail-fast path has a one-line recovery.
assert_pattern_in_file 'scripts/clean-node-modules' \
  "dev.sh diagnostic must reference scripts/clean-node-modules as the remediation entry point" \
  "$DEV_SH"
assert_pattern_in_file 'scripts/clean-node-modules' \
  "dev.ps1 diagnostic must reference scripts/clean-node-modules as the remediation entry point" \
  "$DEV_PS1"

# Diagnostic must point at the troubleshooting skill so an operator hitting
# fail-fast has a playbook, not just a one-liner.
assert_fixed_string_in_file '.llm/skills/quick-launch-dev-troubleshooting/SKILL.md' \
  "dev.sh diagnostic must reference .llm/skills/quick-launch-dev-troubleshooting/SKILL.md" \
  "$DEV_SH"
assert_fixed_string_in_file '.llm/skills/quick-launch-dev-troubleshooting/SKILL.md' \
  "dev.ps1 diagnostic must reference .llm/skills/quick-launch-dev-troubleshooting/SKILL.md" \
  "$DEV_PS1"

# When LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is truthy AND the probe fails,
# the launcher MUST emit a diagnostic explaining that auto-heal was
# explicitly skipped because the operator opted out of install management.
# Locks in the skill-doc promise (.llm/skills/dev-launcher-contracts/SKILL.md +
# .llm/skills/quick-launch-dev-troubleshooting/SKILL.md) that the skip-disabled
# branch is observable, not a silent abort. The fragment "opted out of
# install management" is the stable phrase; both launchers carry it
# verbatim today, and the fixed-string match resists prose reflows
# elsewhere in the message.
assert_fixed_string_in_file 'opted out of install management' \
  "dev.sh must emit a skip-disabled diagnostic when LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is truthy and the probe fails (\"... opted out of install management\")" \
  "$DEV_SH"
assert_fixed_string_in_file 'opted out of install management' \
  "dev.ps1 must emit a skip-disabled diagnostic when LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL is truthy and the probe fails (\"... opted out of install management\")" \
  "$DEV_PS1"

# Main-flow state emission: both `verify_workspace` and `heal_workspace`
# states must be observable in the visible state stream so users and CI
# logs see why install is running twice (or why the launcher aborted on
# a doomed workspace). Accept either `STATE: verify_workspace`-style or
# `Set-StartupState 'verify_workspace'`-style emission.
assert_pattern_in_file 'set_state[[:space:]]+"verify_workspace"|STATE:[[:space:]]+verify_workspace' \
  "dev.sh main flow must emit the verify_workspace startup state" \
  "$DEV_SH"
assert_pattern_in_file 'set_state[[:space:]]+"heal_workspace"|STATE:[[:space:]]+heal_workspace' \
  "dev.sh main flow must emit the heal_workspace startup state" \
  "$DEV_SH"
assert_pattern_in_file "Set-StartupState[[:space:]]+'verify_workspace'" \
  "dev.ps1 main flow must emit the verify_workspace startup state" \
  "$DEV_PS1"
assert_pattern_in_file "Set-StartupState[[:space:]]+'heal_workspace'" \
  "dev.ps1 main flow must emit the heal_workspace startup state" \
  "$DEV_PS1"

# ---------------------------------------------------------------------------
# Ordering invariants: the probe CALL SITE must appear AFTER
# install_frontend_deps AND BEFORE build_backend so the workspace probe
# always runs on the freshest install state and a doomed workspace aborts
# before the backend cold compile burns time. Use byte offsets via awk
# (cheap, portable, mirrors Test-DevPs1BuildBackendPrecedesHealthWait).
#
# Helper: find_call_offset <pattern_ERE> <file> -> byte offset of FIRST
# occurrence (1-based; 0 if not found). Pure awk + match() so it works
# under both gawk and mawk and does not depend on grep -b which has
# different output formats across distros.
# ---------------------------------------------------------------------------

find_call_offset() {
    local pattern="$1"
    local file="$2"
    if [[ ! -f "$file" ]]; then
        echo 0
        return
    fi
    # `pat` is the second arg of match($0, pat) -- a REGEX operand. It is
    # passed via ENVIRON (not `-v`): on gawk 5.2.x the `-v` assignment runs
    # through escape processing and strips an unrecognised `\$` (the anchor
    # at the end of patterns like `install_frontend_deps[[:space:]]+"\$`),
    # turning the regex into `..."$` so the real `$DEV_REPO_ROOT"` call site
    # no longer matches. ENVIRON values are passed verbatim across every awk
    # dialect.
    __CONTRACT_AWK_PATTERN="$pattern" awk '
        BEGIN { off = 0; cum = 0; pat = ENVIRON["__CONTRACT_AWK_PATTERN"] }
        {
            if (off == 0) {
                p = match($0, pat)
                if (p > 0) {
                    off = cum + p
                    exit
                }
            }
            cum += length($0) + 1
        }
        END { print off }
    ' "$file"
}

# awk_impl_diag echoes the active awk implementation's version banner
# (first line). A "call site is missing" failure on conforming source is
# almost always a gawk-vs-mawk regex divergence (gawk strips backslash
# escapes from `-v` assignments; the call-site patterns carry a `\$`
# anchor). Surfacing the implementation in the failure detail makes that
# divergence obvious to the next debugger without re-running under each
# flavor. `awk --version` (GNU) and `awk -W version` (mawk) cover both;
# the `|| true` keeps a version probe failure from aborting under set -e.
awk_impl_diag() {
    local banner
    banner="$( { awk --version 2>/dev/null || awk -W version 2>&1; } | head -n1 || true)"
    : "${banner:=unknown awk}"
    printf '%s' "$banner"
}

check_call_ordering() {
    local file="$1"
    local label="$2"
    local install_pat="$3"
    local probe_pat="$4"
    local build_pat="$5"

    if [[ ! -f "$file" ]]; then
        return
    fi

    # awk_impl_diag is computed LAZILY inside each failing branch that
    # embeds it (below), so the success path — the common case — spawns no
    # extra awk version-probe process.

    # Each call site is matched by a NON-DEFINITION token: the function
    # definitions appear earlier in the file (bash declares verify_*
    # before main(), ps1 declares Test-WorkspaceResolution before the
    # entry block), so we use a token that appears ONLY at the call site
    # to avoid the function-body false positive.
    local off_install off_probe off_build
    off_install="$(find_call_offset "$install_pat" "$file")"
    off_probe="$(find_call_offset "$probe_pat" "$file")"
    off_build="$(find_call_offset "$build_pat" "$file")"

    local awk_diag
    if [[ "$off_install" -eq 0 ]]; then
        awk_diag="$(awk_impl_diag)"
        contract_record_failure \
            "$label install_frontend_deps call site is missing" \
            "${file#"$REPO_ROOT"/}" \
            "ordering" \
            "${install_pat} (awk impl: ${awk_diag})"
        return
    fi
    if [[ "$off_probe" -eq 0 ]]; then
        awk_diag="$(awk_impl_diag)"
        contract_record_failure \
            "$label probe call site is missing" \
            "${file#"$REPO_ROOT"/}" \
            "ordering" \
            "${probe_pat} (awk impl: ${awk_diag})"
        return
    fi
    if [[ "$off_build" -eq 0 ]]; then
        awk_diag="$(awk_impl_diag)"
        contract_record_failure \
            "$label build_backend call site is missing" \
            "${file#"$REPO_ROOT"/}" \
            "ordering" \
            "${build_pat} (awk impl: ${awk_diag})"
        return
    fi

    if (( off_install >= off_probe )); then
        contract_record_failure \
            "$label probe call site must appear AFTER install_frontend_deps (install@${off_install} >= probe@${off_probe})" \
            "${file#"$REPO_ROOT"/}" \
            "ordering" \
            "install->probe"
    fi
    if (( off_probe >= off_build )); then
        contract_record_failure \
            "$label probe call site must appear BEFORE build_backend (probe@${off_probe} >= build@${off_build})" \
            "${file#"$REPO_ROOT"/}" \
            "ordering" \
            "probe->build"
    fi
}

# Ordering cases, one row per launcher, iterated below so the two
# launchers stay in lockstep (no hand-written drift between them). The
# rows are SINGLE-QUOTED parallel bash arrays indexed by the loop, NOT an
# unquoted heredoc: single quotes keep every regex VERBATIM with ZERO
# escape layering, so the obvious form `\$` IS the correct form. This
# avoids the double-backslash footgun an unquoted heredoc would force
# (there a future editor writing the obvious `\$` silently gets a bare
# end-of-line anchor — the exact bug this whole contract exists to fence).
#
# dev.sh call-site tokens: the function bodies use
# `verify_workspace_packages()` (with parens, definition) so the call
# sites omit the parens. The install_frontend_deps and build_backend call
# sites both appear inside main(); the function definitions appear earlier
# (matching `_packages "$`, `_deps "$` with a literal `$` avoids confusion
# with the definitions).
#
# dev.ps1 call-site tokens: `function Install-FrontendDeps(...)` is the
# definition; the call site uses the `-RepoRoot` parameter name; same for
# Test-WorkspaceResolution. The build_backend ordering anchor is the
# `Set-StartupState 'build_backend'` call site (mirrors the precedent set
# by Test-DevPs1BuildBackendPrecedesHealthWait).
#
# The dev.ps1 build pattern contains single quotes (around build_backend),
# so it is the one entry written double-quoted — safe because it carries
# no `$` or backslash to re-interpret.
# (Script-scope arrays — `declare -a`, not `local`, since this runs at
# top level, not inside a function.)
declare -a ord_files=("$DEV_SH" "$DEV_PS1")
declare -a ord_labels=("dev.sh" "dev.ps1")
declare -a ord_install=('install_frontend_deps[[:space:]]+"\$' 'Install-FrontendDeps[[:space:]]+-RepoRoot')
declare -a ord_probe=('verify_workspace_packages[[:space:]]+"\$' 'Test-WorkspaceResolution[[:space:]]+-RepoRoot')
declare -a ord_build=('set_state[[:space:]]+"build_backend"' "Set-StartupState[[:space:]]+'build_backend'")
for _ord_i in "${!ord_files[@]}"; do
    check_call_ordering "${ord_files[$_ord_i]}" "${ord_labels[$_ord_i]}" \
        "${ord_install[$_ord_i]}" "${ord_probe[$_ord_i]}" "${ord_build[$_ord_i]}"
done

# ---------------------------------------------------------------------------
# dev.ps1-only invariants.
# ---------------------------------------------------------------------------

# Probe must invoke `node` DIRECTLY (no cmd.exe routing). node is a real .exe,
# not a .cmd shim, so CreateProcess can launch it without cmd.exe's quote-
# preservation gymnastics. A regression that wraps the probe in
# `cmd.exe /d /c "<node> ..."` would conflate the launcher-shim invariant
# (which DOES need cmd.exe routing for npm.cmd) with the probe invariant
# (which does NOT). We accept the probe invocation patterns
# (`& node`, `& cmd ...` would NOT include `node` inline) but explicitly
# forbid the broken shape.
# The ERE matches the broken `cmd.exe /d /c <quoted?>node ...` shape. The
# character class `[^"'`]` excludes a literal " ' or backtick so a future
# quoting tweak that still wraps the node invocation in cmd.exe routing
# is still detected. The `'\''` sequence inside a single-quoted bash
# string is the canonical way to embed a literal apostrophe.
assert_absent_pattern_in_file 'cmd\.exe[[:space:]]+/d[[:space:]]+/c[[:space:]]+["'\''`]?[^"'\''`]*node[[:space:]]' \
  "dev.ps1 probe must invoke node directly (not via cmd.exe /d /c \"node ...\") -- node is a real .exe, cmd.exe routing is reserved for the npm.cmd shim only" \
  "$DEV_PS1"
assert_pattern_in_file '&[[:space:]]+node[[:space:]]+--input-type=module' \
  "dev.ps1 probe must invoke node directly via the call operator (& node --input-type=module)" \
  "$DEV_PS1"

# Heal MUST NOT spawn a child pwsh process to run clean-node-modules.ps1.
# We are already inside pwsh; `& pwsh -NoProfile -File ...` adds ~500ms
# startup + an extra PID for no functional gain (clean-node-modules.ps1
# already sets $ErrorActionPreference = 'Stop'). The direct call form is
# `& $cleanScript`. This contract scans the body of Invoke-WorkspaceHeal
# specifically -- a `pwsh -NoProfile -File` elsewhere in dev.ps1 (e.g. an
# unrelated helper) would not violate this invariant.
heal_body="$(awk '
    BEGIN { inside = 0; depth = 0; saw_open = 0; NR_inside = 0 }
    /function[[:space:]]+Invoke-WorkspaceHeal/ { inside = 1 }
    inside == 1 {
        print
        # Brace depth tracking: the function body opens with `{` on or
        # after the function line and closes when depth returns to 0.
        n = gsub(/\{/, "{", $0)
        depth += n
        n2 = gsub(/\}/, "}", $0)
        depth -= n2
        if (depth == 0 && inside == 1) {
            # Defer exit until we have seen at least one `{` so a one-liner
            # `function Foo {}` is captured intact, but a function signature
            # whose `{` lives on a later line still works.
            if (NR_inside >= 1 && saw_open == 1) { exit }
        }
        if (n > 0) saw_open = 1
        NR_inside++
    }
' "$DEV_PS1" 2>/dev/null || true)"
if [[ -n "$heal_body" ]]; then
    if grep -Eq '&[[:space:]]+pwsh[[:space:]]+(-NoProfile[[:space:]]+)?-File' <<< "$heal_body"; then
        contract_record_failure \
            "dev.ps1 Invoke-WorkspaceHeal must NOT spawn a child pwsh (& pwsh -NoProfile -File ...) -- we are already inside pwsh, the direct call form (& \$cleanScript) avoids ~500ms startup overhead and an extra PID; see plan/it-looks-like-running-generic-metcalfe.md (Layer 2)" \
            "scripts/dev.ps1" \
            "heal-body" \
            "& pwsh -NoProfile -File"
    fi
fi

# ---------------------------------------------------------------------------
# dev.sh-only invariants.
# ---------------------------------------------------------------------------

# The probe-output globals MUST be declared at the TOP of dev.sh (not inside
# verify_workspace_packages) so any call site -- including future ones --
# can read them under `set -u` without tripping unbound-variable errors.
# Use an awk window: the declarations must appear BEFORE the first
# function() definition. We find the line index of each declaration and
# the index of the first `<name>()` line; the declarations must precede it.
if [[ -f "$DEV_SH" ]]; then
    first_fn_line="$(awk '
        $0 ~ /^[a-zA-Z_][a-zA-Z0-9_]*\(\)[[:space:]]*\{?[[:space:]]*$/ { print NR; exit }
    ' "$DEV_SH")"
    failed_line="$(awk '$0 ~ /^WORKSPACE_PROBE_FAILED_PKG=/ { print NR; exit }' "$DEV_SH")"
    stderr_line="$(awk '$0 ~ /^WORKSPACE_PROBE_LAST_STDERR=/ { print NR; exit }' "$DEV_SH")"
    if [[ -z "$failed_line" ]]; then
        contract_record_failure \
            "dev.sh must declare WORKSPACE_PROBE_FAILED_PKG at file scope so verify_workspace_packages's caller can read it under set -u" \
            "scripts/dev.sh" \
            "global" \
            'WORKSPACE_PROBE_FAILED_PKG=""'
    elif [[ -n "$first_fn_line" && "$failed_line" -gt "$first_fn_line" ]]; then
        contract_record_failure \
            "dev.sh must declare WORKSPACE_PROBE_FAILED_PKG BEFORE the first function definition (declared at line $failed_line; first fn at line $first_fn_line)" \
            "scripts/dev.sh" \
            "global-ordering" \
            'WORKSPACE_PROBE_FAILED_PKG=""'
    fi
    if [[ -z "$stderr_line" ]]; then
        contract_record_failure \
            "dev.sh must declare WORKSPACE_PROBE_LAST_STDERR at file scope so verify_workspace_packages's caller can read it under set -u" \
            "scripts/dev.sh" \
            "global" \
            'WORKSPACE_PROBE_LAST_STDERR=""'
    elif [[ -n "$first_fn_line" && "$stderr_line" -gt "$first_fn_line" ]]; then
        contract_record_failure \
            "dev.sh must declare WORKSPACE_PROBE_LAST_STDERR BEFORE the first function definition (declared at line $stderr_line; first fn at line $first_fn_line)" \
            "scripts/dev.sh" \
            "global-ordering" \
            'WORKSPACE_PROBE_LAST_STDERR=""'
    fi
fi

contract_finish
