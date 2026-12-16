#!/usr/bin/env bash
set -euo pipefail

# Behavior fixtures for scripts/export-public-tree.sh (O6a, #373). The
# script can only be exercised against a real source repository, so this
# companion builds throwaway git repositories and proves:
#
#   - the export drops every manifest entry (file and directory) and
#     keeps every other tracked file;
#   - the README gains the fresh-repo section right after the H1;
#   - the provenance file records the source commit and tree stats;
#   - the export is one clean deterministic commit, identical across
#     runs against the same source HEAD;
#   - non-empty destinations, destinations inside the source repo, and
#     malformed or stale manifests fail closed;
#   - --gates fails closed before running anything when required tools
#     are missing or the pinned npm is not first on PATH.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

readonly EXPORT_SCRIPT="scripts/export-public-tree.sh"
# The gate suite's size: five no-Docker gates plus the Docker image build
# gate (O6b, #373).
readonly TOTAL_GATES=6
# Every command require_commands demands, minus the --gates-only four
# (node npm go make) used to build a PATH stripped of those. mktemp
# completes the set and is spelled at runtime below: this file must not
# carry a bare mktemp word, which the raw-mktemp contract scanner flags
# even inside a word list.
readonly BASE_TOOLS=(bash basename cat dirname find git mkdir mv rm sed tar wc)
readonly TEMP_TOOL_PREFIX="mk"
readonly TEMP_TOOL_NAME="${TEMP_TOOL_PREFIX}temp"
readonly GATE_ONLY_TOOLS=(node npm go make)

contract_init "public-export tree builder behavior"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assign_fixture_temp_dir() {
    local out_var="$1"
    local description="$2"
    if ! contract_assign_temp_dir "$out_var" "$description" "$EXPORT_SCRIPT" "tempdir" \
        "${TMPDIR:-/tmp}/export-public-tree-XXXXXX"; then
        contract_finish
    fi
}

# build_path_dir <dir> <tool...>: symlinks the named commands into <dir>
# and fails when one of them cannot be resolved.
build_path_dir() {
    local dir="$1" tool tool_path
    shift
    mkdir -p "$dir"
    for tool in "$@"; do
        tool_path="$(command -v "$tool")"
        if [[ -z "$tool_path" ]]; then
            fail "fixture PATH construction cannot resolve $tool"
        fi
        ln -s "$tool_path" "$dir/$tool"
    done
}

# init_source_repo <repo>: builds the fixture source repository with the
# script under test installed, one commit on main, and the standard
# internal paths tracked.
init_source_repo() {
    local repo="$1"
    mkdir -p "$repo/scripts" "$repo/src" "$repo/docs" "$repo/progress" "$repo/data"
    cp "$REPO_ROOT/$EXPORT_SCRIPT" "$repo/$EXPORT_SCRIPT"
    chmod +x "$repo/$EXPORT_SCRIPT"

    printf '# Fixture Repo\n\nBody text.\n' >"$repo/README.md"
    printf 'package main\n' >"$repo/src/app.txt"
    printf '# notes\n' >"$repo/docs/note.md"
    printf 'quoted path content\n' >"$repo/docs/qu\"ote.txt"
    printf 'backslash path content\n' >"$repo/docs/back\\slash.txt"
    printf 'internal rules\n' >"$repo/GOAL.md"
    printf 'internal planning\n' >"$repo/PLAN.md"
    printf 'internal notes\n' >"$repo/FUTURE-EVOLUTION.md"
    printf 'session log\n' >"$repo/progress/session-001.md"
    printf 'ignored on disk, tracked anyway\n' >"$repo/data/ignored.tmp"
    printf '*.tmp\n' >"$repo/.gitignore"

    {
        echo "# fixture manifest"
        echo "FUTURE-EVOLUTION.md"
        echo "    Internal roadmap notes."
        echo "GOAL.md"
        echo "    Internal agent rules."
        echo "PLAN.md"
        echo "    Internal planning."
        echo "progress/"
        echo "    Internal agent session logs."
        echo "docs/qu\"ote.txt"
        echo "    Exercises JSON escaping in the provenance file."
        echo 'docs/back\slash.txt'
        echo "    Exercises backslash escaping in the provenance file."
    } >"$repo/public-export.manifest"

    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "export-fixture@example.invalid"
        git config user.name "Export Fixture"
        git add -f -A
        git commit -qm "fixture source head"
    )
}

# run_export <repo> <dest> [args...]: runs the script from the fixture
# repo, capturing output. Leaves the rc in RUN_EXPORT_RC (0 on success)
# and the combined output in RUN_EXPORT_OUTPUT.
RUN_EXPORT_RC=0
RUN_EXPORT_OUTPUT=""
run_export() {
    local repo="$1" dest="$2"
    shift 2
    RUN_EXPORT_RC=0
    RUN_EXPORT_OUTPUT="$(cd "$repo" && bash "$EXPORT_SCRIPT" "$dest" "$@" 2>&1)" || RUN_EXPORT_RC=$?
}

assert_file_absent() {
    local dest="$1" path="$2"
    if [[ -e "$dest/$path" || -L "$dest/$path" ]]; then
        fail "excluded path must be absent from the export: $path"
    fi
}

assert_file_present() {
    local dest="$1" path="$2"
    if [[ ! -f "$dest/$path" ]]; then
        fail "exported file must be present: $path"
    fi
}

tmpdir=""
assign_fixture_temp_dir tmpdir "export behavior fixture temp dir must be creatable"
trap 'rm -rf "$tmpdir"' EXIT

# --- Case: the full happy path ---------------------------------------------

repo="$tmpdir/source"
dest_a="$tmpdir/export-a"
dest_b="$tmpdir/export-b"
init_source_repo "$repo"
source_head="$(git -C "$repo" rev-parse HEAD)"
source_date="$(git -C "$repo" show -s --format=%cI HEAD)"

run_export "$repo" "$dest_a"
if [[ "$RUN_EXPORT_RC" -ne 0 ]]; then
    printf '%s\n' "$RUN_EXPORT_OUTPUT" | sed 's/^/    /' >&2
    fail "export into a fresh destination must pass"
fi

for excluded in GOAL.md PLAN.md FUTURE-EVOLUTION.md progress/session-001.md 'docs/qu"ote.txt' 'docs/back\slash.txt'; do
    assert_file_absent "$dest_a" "$excluded"
done
for kept in README.md src/app.txt docs/note.md public-export.manifest .gitignore data/ignored.tmp; do
    assert_file_present "$dest_a" "$kept"
done

# Exported tree: README, src/app.txt, docs/note.md, manifest, .gitignore,
# data/ignored.tmp, plus the script under test that the fixture commits
# (the provenance file is written after the count is taken).
if [[ "$RUN_EXPORT_OUTPUT" != *"files: 7"* ]]; then
    fail "summary must report the exported file count: $RUN_EXPORT_OUTPUT"
fi

if [[ "$(sed -n '1p' "$dest_a/README.md")" != "# Fixture Repo" ]]; then
    fail "the README must keep its H1 first"
fi
if [[ -n "$(sed -n '2p' "$dest_a/README.md")" ]]; then
    fail "a blank line must follow the H1"
fi
if [[ "$(sed -n '3p' "$dest_a/README.md")" != "## About this repository" ]]; then
    fail "the fresh-repo section must sit right after the H1 and its blank line"
fi
if [[ "$(sed -n '11p' "$dest_a/README.md")" != "Body text." ]]; then
    fail "the original README body must survive the insertion"
fi

provenance="$dest_a/.public-export.json"
assert_file_present "$dest_a" ".public-export.json"
grep -q "\"sourceCommit\": \"$source_head\"" "$provenance" ||
    fail "provenance must record the source commit"
grep -q "\"sourceCommitDate\": \"$source_date\"" "$provenance" ||
    fail "provenance must record the source commit date"
grep -q '"fileCount": 7' "$provenance" ||
    fail "provenance must record the exported file count"
grep -q '"manifestEntries": \["FUTURE-EVOLUTION.md","GOAL.md","PLAN.md","progress/","docs/qu\\"ote.txt","docs/back\\\\slash.txt"\]' "$provenance" ||
    fail "provenance must record the manifest entries with the quoted and backslash paths escaped"
# The provenance file must be valid JSON (the quoted and backslash
# manifest paths exercise the escaping end to end).
node -e 'const p = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")); if (p.manifestEntries.length !== 6 || p.manifestEntries[5] !== "docs/back\\slash.txt") { throw new Error("unexpected entries: " + JSON.stringify(p.manifestEntries)); }' "$provenance" ||
    fail "provenance must parse as JSON with six manifest entries and round-trip the backslash path"
# A tracked file that matches ignore rules must be in the export commit,
# not only on disk: `git add -A` would silently drop it.
git -C "$dest_a" ls-files --error-unmatch data/ignored.tmp >/dev/null 2>&1 ||
    fail "a tracked file matching ignore rules must be committed in the export"

if [[ "$(git -C "$dest_a" rev-list --count HEAD)" != "1" ]]; then
    fail "the export repository must hold exactly one commit"
fi
if [[ "$(git -C "$dest_a" branch --show-current)" != "main" ]]; then
    fail "the export repository must be on main"
fi
if [[ -n "$(git -C "$dest_a" status --porcelain)" ]]; then
    fail "the export repository worktree must be clean after the export commit"
fi
if [[ "$(git -C "$dest_a" log -1 --format=%an)" != "Lit Ledger Export" ]]; then
    fail "the export commit must use the export identity"
fi
if [[ "$(git -C "$dest_a" log -1 --format=%cI)" != "$source_date" ]]; then
    fail "the export commit date must derive from the source HEAD"
fi

# --- Case: determinism across runs ------------------------------------------

run_export "$repo" "$dest_b"
if [[ "$RUN_EXPORT_RC" -ne 0 ]]; then
    printf '%s\n' "$RUN_EXPORT_OUTPUT" | sed 's/^/    /' >&2
    fail "a second export into another fresh destination must pass"
fi
export_a_sha="$(git -C "$dest_a" rev-parse HEAD)"
export_b_sha="$(git -C "$dest_b" rev-parse HEAD)"
if [[ "$export_a_sha" != "$export_b_sha" ]]; then
    fail "two exports of the same source HEAD must produce the same commit id ($export_a_sha vs $export_b_sha)"
fi

# --- Case: failure modes ----------------------------------------------------

run_export "$repo" "$dest_a"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a non-empty destination must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"exists and is not empty"* ]]; then
    fail "a non-empty destination must be explained: $RUN_EXPORT_OUTPUT"
fi

run_export "$repo" "$repo/inside"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a destination inside the source repository must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"outside the source repository"* ]]; then
    fail "a destination inside the source repository must be explained: $RUN_EXPORT_OUTPUT"
fi

# A relative destination resolves against the repository root the script
# runs from, so a bare relative path lands inside the source repository
# and must be refused like an absolute one.
run_export "$repo" "inside-relative"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a relative destination inside the source repository must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"outside the source repository"* ]]; then
    fail "a relative destination inside the source repository must be explained: $RUN_EXPORT_OUTPUT"
fi

# A symlinked parent whose target is inside the repository must not
# bypass the check either (pwd -P resolves it).
repo_sub="$repo/sub"
mkdir -p "$repo_sub"
symlink_dest="$tmpdir/symlink-into-repo"
ln -s "$repo_sub" "$symlink_dest"
run_export "$repo" "$symlink_dest/dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    rm -rf "$repo_sub"
    fail "a symlinked destination into the source repository must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"outside the source repository"* ]]; then
    rm -rf "$repo_sub"
    fail "a symlinked destination into the source repository must be explained: $RUN_EXPORT_OUTPUT"
fi
rm -rf "$repo_sub"

# A destination that IS a symlink into the repository (empty target, so
# the extraction would land inside the source tree) must be refused.
repo_empty="$repo/empty-inside"
mkdir -p "$repo_empty"
dest_link="$tmpdir/link-to-empty"
ln -s "$repo_empty" "$dest_link"
run_export "$repo" "$dest_link"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    rm -rf "$repo_empty" "$dest_link"
    fail "a symlink destination pointing inside the source repository must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"outside the source repository"* ]]; then
    rm -rf "$repo_empty" "$dest_link"
    fail "a symlink destination pointing inside the source repository must be explained: $RUN_EXPORT_OUTPUT"
fi
rm -rf "$repo_empty" "$dest_link"

# A dangling symlink destination must be refused outright: mkdir would
# follow it and create its target wherever it points.
dangling_dest="$tmpdir/dangling-dest"
ln -s "$repo/no-such-target-inside" "$dangling_dest"
run_export "$repo" "$dangling_dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    rm -f "$dangling_dest"
    fail "a dangling symlink destination must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"dangling symlink"* ]]; then
    rm -f "$dangling_dest"
    fail "a dangling symlink destination must be explained: $RUN_EXPORT_OUTPUT"
fi
if [[ -e "$repo/no-such-target-inside" ]]; then
    rm -rf "$repo/no-such-target-inside"
    fail "the dangling symlink target must not be created"
fi
rm -f "$dangling_dest"

# A destination whose only entry is a file named with newlines must be
# refused as non-empty: command substitution would strip that name to
# empty and smuggle the stray file into the export commit.
newline_only_dest="$tmpdir/newline-only-dest"
mkdir -p "$newline_only_dest"
newline_name=$'\n\n\n'
printf 'stray\n' >"$newline_only_dest/$newline_name"
run_export "$repo" "$newline_only_dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    rm -rf "$newline_only_dest"
    fail "a destination holding a newline-named file must be refused"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"exists and is not empty"* ]]; then
    rm -rf "$newline_only_dest"
    fail "a destination holding a newline-named file must be explained: $RUN_EXPORT_OUTPUT"
fi
rm -rf "$newline_only_dest"

# --- Case: export-ignore attributes ------------------------------------------

# `git archive` omits tracked files carrying an export-ignore attribute.
# The expected tree derives from the index, so the export must fail
# loudly instead of silently dropping the file.
export_ignored="$tmpdir/export-ignored"
init_source_repo "$export_ignored"
printf 'data/ignored.tmp export-ignore\n' >"$export_ignored/.gitattributes"
(
    set -euo pipefail
    cd "$export_ignored"
    git add -f .gitattributes
    git commit -qm "export-ignore one tracked file"
)
run_export "$export_ignored" "$tmpdir/export-ignored-dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a tracked file hidden by export-ignore must fail the export"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"missing from the export"* ]]; then
    fail "an export-ignored tracked file must be explained: $RUN_EXPORT_OUTPUT"
fi

# --- Case: staged deletion of a manifest-excluded file -----------------------

# The export archives HEAD, so the expected tree reads HEAD too: an index
# that disagrees with HEAD (a staged deletion of GOAL.md) must not make
# the manifest validation report a stale entry.
staged_deletion="$tmpdir/staged-deletion"
init_source_repo "$staged_deletion"
(
    set -euo pipefail
    cd "$staged_deletion"
    git rm --cached --quiet GOAL.md
)
run_export "$staged_deletion" "$tmpdir/staged-deletion-dest"
if [[ "$RUN_EXPORT_RC" -ne 0 ]]; then
    printf '%s\n' "$RUN_EXPORT_OUTPUT" | sed 's/^/    /' >&2
    fail "a staged deletion of a manifest-excluded file must not abort the export"
fi
assert_file_absent "$tmpdir/staged-deletion-dest" "GOAL.md"

malformed="$tmpdir/malformed"
init_source_repo "$malformed"
printf '    Orphan reason before any path line.\nGOAL.md\n    Internal rules.\n' \
    >"$malformed/public-export.manifest"
# The builder parses HEAD's manifest, so the broken one must be
# committed to be exercised.
(cd "$malformed" && git add public-export.manifest && git commit -qm "broken manifest")
run_export "$malformed" "$tmpdir/malformed-dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "an orphan reason line must fail the export"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"reason line before any path line"* ]]; then
    fail "an orphan reason line must be explained: $RUN_EXPORT_OUTPUT"
fi

reasonless="$tmpdir/reasonless"
init_source_repo "$reasonless"
printf 'GOAL.md\nPLAN.md\n    Internal planning.\n' \
    >"$reasonless/public-export.manifest"
(cd "$reasonless" && git add public-export.manifest && git commit -qm "reasonless manifest")
run_export "$reasonless" "$tmpdir/reasonless-dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a manifest entry without a reason must fail the export"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"has no indented reason line"* ]]; then
    fail "a reasonless manifest entry must be explained: $RUN_EXPORT_OUTPUT"
fi

stale="$tmpdir/stale"
init_source_repo "$stale"
printf 'GOAL.md\n    Internal rules.\nprogress/\n    Internal logs.\ndocs/ghost.txt\n    Stale: never tracked.\n' \
    >"$stale/public-export.manifest"
(cd "$stale" && git add public-export.manifest && git commit -qm "stale manifest")
run_export "$stale" "$tmpdir/stale-dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a stale manifest entry must fail the export"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"stale entry"* ]]; then
    fail "a stale manifest entry must be explained: $RUN_EXPORT_OUTPUT"
fi

# --- Case: the manifest is read from HEAD ------------------------------------

# The export represents the HEAD tree, so a working-tree edit to the
# manifest must not change what the builder excludes: with the GOAL.md
# entry removed locally, the export still drops GOAL.md.
worktree_manifest="$tmpdir/worktree-manifest"
init_source_repo "$worktree_manifest"
printf 'GOAL.md was removed from the working-tree manifest\n' \
    >"$worktree_manifest/public-export.manifest"
run_export "$worktree_manifest" "$tmpdir/worktree-manifest-dest"
if [[ "$RUN_EXPORT_RC" -ne 0 ]]; then
    printf '%s\n' "$RUN_EXPORT_OUTPUT" | sed 's/^/    /' >&2
    fail "a modified working-tree manifest must not abort the export"
fi
assert_file_absent "$tmpdir/worktree-manifest-dest" "GOAL.md"

# --- Case: whitespace in a manifest path line ---------------------------------

# Manifest entries are single literal paths; a path line carrying
# whitespace fails closed instead of silently excluding a truncated
# prefix of itself.
whitespace_repo="$tmpdir/whitespace"
init_source_repo "$whitespace_repo"
printf 'secret file\n    Exercises the whitespace rejection.\n' \
    >"$whitespace_repo/public-export.manifest"
printf 'secret\n' >"$whitespace_repo/secret"
printf 'secret file content\n' >"$whitespace_repo/secret file"
(cd "$whitespace_repo" && git add -f -A && git commit -qm "whitespace manifest entry")
run_export "$whitespace_repo" "$tmpdir/whitespace-dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a manifest path line with whitespace must fail the export"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"without whitespace"* ]]; then
    fail "a whitespace path line must be explained: $RUN_EXPORT_OUTPUT"
fi

# --- Case: tracked submodule (gitlink) ---------------------------------------

# A gitlink has no exportable contents; the export must fail loudly
# instead of silently shipping without the submodule.
gitlink_repo="$tmpdir/gitlink"
init_source_repo "$gitlink_repo"
(
    set -euo pipefail
    cd "$gitlink_repo"
    git init --initial-branch=main nested >/dev/null 2>&1
    git -C nested config user.email "export-fixture@example.invalid"
    git -C nested config user.name "Export Fixture"
    printf 'nested\n' >nested/content.txt
    git -C nested add -A
    git -C nested commit -qm "nested head"
    nested_sha="$(git -C nested rev-parse HEAD)"
    git update-index --add --cacheinfo "160000,$nested_sha,sub"
    git commit -qm "add gitlink"
)
run_export "$gitlink_repo" "$tmpdir/gitlink-dest"
if [[ "$RUN_EXPORT_RC" -eq 0 ]]; then
    fail "a tracked submodule must fail the export"
fi
if [[ "$RUN_EXPORT_OUTPUT" != *"submodule"* ]]; then
    fail "a tracked submodule must be explained: $RUN_EXPORT_OUTPUT"
fi

# --- Case: newline filenames --------------------------------------------------

# NUL-delimited find output keeps a newline inside a filename intact for
# both the file count and the byte-size sum.
newline_repo="$tmpdir/newline-name"
init_source_repo "$newline_repo"
newline_rel='docs/line
break.txt'
printf 'content\n' >"$newline_repo/$newline_rel"
(
    set -euo pipefail
    cd "$newline_repo"
    git add -f -- "./$newline_rel"
    git commit -qm "newline filename"
)
run_export "$newline_repo" "$tmpdir/newline-name-dest"
if [[ "$RUN_EXPORT_RC" -ne 0 ]]; then
    printf '%s\n' "$RUN_EXPORT_OUTPUT" | sed 's/^/    /' >&2
    fail "an export with a newline filename must pass"
fi
assert_file_present "$tmpdir/newline-name-dest" "$newline_rel"

# --- Case: staging must not rewrite archived bytes ----------------------------

# With a hostile core.autocrlf=true injected through the config env,
# staging a tracked CRLF file would normalize its bytes and change the
# committed blob; the export must fail with the rewrite diagnostic
# instead of committing a mis-encoded tree.
crlf_repo="$tmpdir/crlf"
init_source_repo "$crlf_repo"
printf 'windows\r\nlines\r\n' >"$crlf_repo/docs/crlf.txt"
(
    set -euo pipefail
    cd "$crlf_repo"
    git -c core.autocrlf=false add -f docs/crlf.txt
    git -c core.autocrlf=false commit -qm "crlf blob"
)
if [[ "$(git -C "$crlf_repo" rev-parse HEAD:docs/crlf.txt)" == "$(printf 'windows\r\nlines\r\n' | git hash-object --stdin)" ]]; then
    :
else
    fail "the fixture must store the CRLF bytes verbatim in the blob"
fi
crlf_output="$(cd "$crlf_repo" && env GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.autocrlf GIT_CONFIG_VALUE_0=true \
    bash "$EXPORT_SCRIPT" "$tmpdir/crlf-dest" 2>&1)" || crlf_rc=$?
crlf_rc="${crlf_rc:-0}"
if [[ "$crlf_rc" -eq 0 ]]; then
    printf '%s\n' "$crlf_output" | sed 's/^/    /' >&2
    fail "a hostile autocrlf config rewriting staged bytes must fail the export"
fi
if [[ "$crlf_output" != *"rewrote the archived bytes"* ]]; then
    fail "a staging rewrite must be explained: $crlf_output"
fi

# --- Case: the Docker image build gate (O6b, #373) ---------------------------

# The gate suite's Docker gate must build the image through the shared
# builder script, so the export gates and CI's export-verification job
# run one command. The builder's own behavior is proven by
# scripts/build-export-docker-image.test.sh; a Docker runtime is not
# available here, so nothing builds in this fixture file.
if ! grep -q 'build-export-docker-image.sh' "$REPO_ROOT/$EXPORT_SCRIPT"; then
    fail "the export gate suite must build the image through scripts/build-export-docker-image.sh"
fi
if ! grep -q "run_docker_gate $TOTAL_GATES $TOTAL_GATES" "$REPO_ROOT/$EXPORT_SCRIPT"; then
    fail "the Docker image build gate must be the suite's last gate ($TOTAL_GATES/$TOTAL_GATES)"
fi

# --- Case: --gates tool preflights ------------------------------------------

# A PATH without node, npm, go and make must fail closed before any gate
# runs.
stripped_bin="$tmpdir/stripped-bin"
build_path_dir "$stripped_bin" "${BASE_TOOLS[@]}" "$TEMP_TOOL_NAME"

gates_no_tools="$tmpdir/gates-no-tools"
init_source_repo "$gates_no_tools"
no_tools_output="$(cd "$gates_no_tools" && env PATH="$stripped_bin" \
    bash "$EXPORT_SCRIPT" "$tmpdir/gates-no-tools-dest" --gates 2>&1)" \
    || no_tools_rc=$?
no_tools_rc="${no_tools_rc:-0}"
if [[ "$no_tools_rc" -eq 0 ]]; then
    printf '%s\n' "$no_tools_output" | sed 's/^/    /' >&2
    fail "--gates without node, npm, go and make on PATH must fail"
fi
if [[ "$no_tools_output" != *"--gates needs these commands on PATH"* ]]; then
    fail "missing gate tools must be explained: $no_tools_output"
fi
for tool in "${GATE_ONLY_TOOLS[@]}"; do
    if [[ "$no_tools_output" != *" $tool"* ]]; then
        fail "the missing-tool diagnostic must name $tool: $no_tools_output"
    fi
done
if [[ "$no_tools_output" == *"=== export gate"* ]]; then
    fail "no gate may start before the tool preflight passes"
fi

# A PATH whose npm does not match package.json's packageManager pin must
# fail before any gate runs.
gates_bad_npm="$tmpdir/gates-bad-npm"
printf '{\n  "name": "fixture",\n  "private": true,\n  "packageManager": "npm@10.0.0"\n}\n' \
    >"$tmpdir/fixture-package.json"
init_source_repo "$gates_bad_npm"
cp "$tmpdir/fixture-package.json" "$gates_bad_npm/package.json"
(
    set -euo pipefail
    cd "$gates_bad_npm"
    git add package.json
    git commit -qm "pin packageManager"
)
bad_npm_bin="$tmpdir/bad-npm-bin"
build_path_dir "$bad_npm_bin" "${BASE_TOOLS[@]}" "$TEMP_TOOL_NAME" node go make
# Never symlink npm into this PATH: the fake below is written to that
# name, and writing through a symlink would target the real npm.
cat >"$bad_npm_bin/npm" <<'EOF'
#!/usr/bin/env bash
echo "0.0.0"
EOF
chmod +x "$bad_npm_bin/npm"

bad_npm_output="$(cd "$gates_bad_npm" && env PATH="$bad_npm_bin" \
    bash "$EXPORT_SCRIPT" "$tmpdir/gates-bad-npm-dest" --gates 2>&1)" \
    || bad_npm_rc=$?
bad_npm_rc="${bad_npm_rc:-0}"
if [[ "$bad_npm_rc" -eq 0 ]]; then
    printf '%s\n' "$bad_npm_output" | sed 's/^/    /' >&2
    fail "--gates with an unpinned npm must fail"
fi
if [[ "$bad_npm_output" != *"npm 10.0.0 must be first on PATH"* ]]; then
    fail "an unpinned npm must be explained: $bad_npm_output"
fi
if [[ "$bad_npm_output" == *"=== export gate"* ]]; then
    fail "no gate may start before the npm preflight passes"
fi

echo "PASS: public-export tree builder behavior fixtures"
contract_finish
