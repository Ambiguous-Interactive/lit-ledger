#!/usr/bin/env bash
set -euo pipefail

# Public export tree builder (Focus item O6a, #373; consumer O7 cutover,
# #376; decision ADR 0011).
#
# The public repo starts from a fresh single commit of a verified export,
# and the tracked tree IS the public tree. This script turns `git
# archive HEAD` of the source repo into that verified export:
#
#   1. extracts the tracked tree into <dest>;
#   2. applies public-export.manifest (O5): removes every excluded path;
#   3. inserts the fresh-repo "About this repository" README section;
#   4. writes .public-export.json provenance and creates a fresh git
#      repository with exactly one deterministic commit;
#   5. with --gates, runs the export verification gate suite inside the
#      export directory with LIT_LEDGER_PUBLIC_EXPORT=1 exported for the
#      guardrails that read manifest-excluded files (the PLAN.md guards).
#
# Gates (in order): secret scan (O2), api-client contract, dependency
# license gate (O1), and `make agent-workflow-checks`. The Docker image
# build gate (O6b, #373) builds the production image from the export
# through scripts/build-export-docker-image.sh; without a Docker runtime
# on PATH it is skipped with a note, and CI's export-verification job
# (.github/workflows/ci.yml) owns the authoritative run.
#
# Determinism: the export commit's identity and dates derive only from
# the source HEAD, so two runs against the same source HEAD produce the
# same commit id in the export.
#
# Usage:
#   scripts/export-public-tree.sh <dest> [--gates]
#
# Caller requirements for --gates (see GOAL.md "Devcontainer setup"):
#   - the npm version pinned in package.json packageManager first on PATH
#   - the go.mod toolchain selected (GOTOOLCHAIN/GOROOT prefix)

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# Physical resolution: a checkout reached through a symlinked path must
# compare destinations against the real tree, not the symlink prefix.
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd -P)"
cd "$REPO_ROOT"

readonly MANIFEST_FILE="public-export.manifest"
readonly PROVENANCE_FILE=".public-export.json"
readonly EXPORT_ENV_VAR="LIT_LEDGER_PUBLIC_EXPORT"
readonly EXPORT_IDENTITY_NAME="Lit Ledger Export"
readonly EXPORT_IDENTITY_EMAIL="export@litledger.invalid"

die() {
    echo "export-public-tree: $1" >&2
    exit 1
}

usage() {
    cat <<'EOF'
usage: scripts/export-public-tree.sh <dest> [--gates]

  <dest>     output directory; must not exist, or must exist and be empty
  --gates    also run the export verification gate suite inside <dest>

With --gates the script needs the npm version pinned in package.json
packageManager first on PATH and the go.mod toolchain selected (see
GOAL.md "Devcontainer setup"). The Docker image build gate runs only
where docker exists on PATH; without it the gate is skipped and CI's
export-verification job runs it.
EOF
}

# ---------------------------------------------------------------------------
# Manifest parsing (block format: path line at column 0, indented reason
# lines; '#' comments and blank lines ignored). EXCLUDE_PATHS and
# EXCLUDE_DIR_FLAGS are parallel arrays: EXCLUDE_DIR_FLAGS[i] is "dir"
# when EXCLUDE_PATHS[i] ends with a trailing slash, "file" otherwise.
# ---------------------------------------------------------------------------

EXCLUDE_PATHS=()
EXCLUDE_DIR_FLAGS=()

# parse_manifest <manifest-file>: parses the block-format manifest the
# caller extracted. Main always hands in the HEAD copy: the export
# represents the HEAD tree, so a modified working-tree manifest must
# not diverge from the tree it claims to exclude for.
parse_manifest() {
    local manifest_source="$1"
    local line reason_seen=false current_path="" parse_errors=0
    local -a raw_lines=()

    if [[ ! -f "$manifest_source" ]]; then
        die "$MANIFEST_FILE must exist in HEAD"
    fi

    while IFS= read -r line || [[ -n "$line" ]]; do
        raw_lines+=("$line")
    done <"$manifest_source"

    for line in "${raw_lines[@]+"${raw_lines[@]}"}"; do
        line="${line%$'\r'}"
        if [[ -z "$line" || "$line" == "#"* ]]; then
            continue
        fi
        if [[ "$line" == [[:space:]]* ]]; then
            # Reason body: its presence is what matters here; the text
            # is for reviewers of the manifest itself. An indented line
            # before any path line is malformed.
            if [[ -z "$current_path" ]]; then
                echo "export-public-tree: $MANIFEST_FILE has an indented reason line before any path line" >&2
                parse_errors=$((parse_errors + 1))
                continue
            fi
            reason_seen=true
            continue
        fi
        if [[ -n "$current_path" && "$reason_seen" == false ]]; then
            echo "export-public-tree: $MANIFEST_FILE entry '$current_path' has no indented reason line" >&2
            parse_errors=$((parse_errors + 1))
        fi
        if [[ "$line" == *[[:space:]]* ]]; then
            # Manifest entries are single literal paths. Accepting a
            # prefix of a whitespace-containing line would silently
            # exclude the wrong path, so any whitespace fails closed.
            echo "export-public-tree: $MANIFEST_FILE path lines must be a single path without whitespace: $line" >&2
            parse_errors=$((parse_errors + 1))
            current_path=""
            reason_seen=false
            continue
        fi
        current_path="$line"
        reason_seen=false
        if [[ -z "$current_path" ]]; then
            echo "export-public-tree: $MANIFEST_FILE has a path line without a path" >&2
            parse_errors=$((parse_errors + 1))
            current_path=""
            continue
        fi
        if [[ "$current_path" == /* || "$current_path" == *".."* ]]; then
            echo "export-public-tree: $MANIFEST_FILE entry '$current_path' must be repo-relative without '..'" >&2
            parse_errors=$((parse_errors + 1))
            current_path=""
            continue
        fi
        EXCLUDE_PATHS+=("$current_path")
        if [[ "$current_path" == */ ]]; then
            EXCLUDE_DIR_FLAGS+=("dir")
        else
            EXCLUDE_DIR_FLAGS+=("file")
        fi
    done

    if [[ -n "$current_path" && "$reason_seen" == false ]]; then
        echo "export-public-tree: $MANIFEST_FILE entry '$current_path' has no indented reason line" >&2
        parse_errors=$((parse_errors + 1))
    fi
    if (( parse_errors > 0 )); then
        die "$MANIFEST_FILE in HEAD is malformed ($parse_errors error(s)); fix it before exporting"
    fi
    if [[ ${#EXCLUDE_PATHS[@]} -eq 0 ]]; then
        die "$MANIFEST_FILE in HEAD must list at least one excluded path"
    fi
}

# path_matches_entry returns 0 when <path> — a tar entry without its
# trailing slash — is covered by manifest entry <index>. A directory
# entry covers the directory itself and everything under it. Entries
# are literal paths: the manifest side stays quoted so backslashes and
# glob metacharacters in a filename compare literally.
path_matches_entry() {
    local path="$1" index="$2" base
    if [[ "${EXCLUDE_DIR_FLAGS[index]}" == "dir" ]]; then
        base="${EXCLUDE_PATHS[index]%/}"
        [[ "$path" == "$base" || "$path" == "$base/"* ]]
    else
        [[ "$path" == "${EXCLUDE_PATHS[index]}" ]]
    fi
}

# is_excluded returns 0 when <path> is covered by any manifest entry.
is_excluded() {
    local path="$1" i
    for ((i = 0; i < ${#EXCLUDE_PATHS[@]}; i++)); do
        if path_matches_entry "$path" "$i"; then
            return 0
        fi
    done
    return 1
}

# ---------------------------------------------------------------------------
# Tree building
# ---------------------------------------------------------------------------

parse_args() {
    DEST=""
    RUN_GATES=false
    while (($# > 0)); do
        case "$1" in
            --gates)
                RUN_GATES=true
                shift
                ;;
            --help|-h)
                usage
                exit 0
                ;;
            -*)
                die "unknown argument: $1 (see --help)"
                ;;
            *)
                if [[ -n "$DEST" ]]; then
                    die "exactly one <dest> is required (got '$DEST' and '$1')"
                fi
                DEST="$1"
                shift
                ;;
        esac
    done
    if [[ -z "$DEST" ]]; then
        usage >&2
        exit 2
    fi
}

# dir_has_entries reports whether <dir> holds any entry at all.
# NUL-delimited find output instead of `ls` keeps command substitution
# from stripping a filename made only of newlines into "empty".
dir_has_entries() {
    local dir="$1" entry
    while IFS= read -r -d '' entry; do
        return 0
    done < <(find "$dir" -mindepth 1 -maxdepth 1 -print0)
    return 1
}

validate_dest() {
    local dest="$1" dest_parent dest_abs
    if [[ -L "$dest" ]]; then
        # A symlink destination is always resolved first: a dangling
        # symlink has no usable target, and a live one must pass the
        # containment check against its physical target below — mkdir
        # would otherwise follow it into the source repository.
        if [[ ! -e "$dest" ]]; then
            die "destination '$dest' is a dangling symlink; remove it or pick another destination"
        fi
        dest_abs="$(cd "$dest" && pwd -P)"
        if [[ ! -d "$dest_abs" ]]; then
            die "destination '$dest' is a symlink to something that is not a directory"
        fi
        if dir_has_entries "$dest_abs"; then
            die "destination '$dest' exists and is not empty; remove it or pick another destination"
        fi
    elif [[ -e "$dest" ]]; then
        if [[ ! -d "$dest" ]]; then
            die "destination '$dest' exists and is not a directory"
        fi
        if dir_has_entries "$dest"; then
            die "destination '$dest' exists and is not empty; remove it or pick another destination"
        fi
        # The destination may itself be a symlink; resolving AFTER the
        # cd (pwd -P) canonicalizes the whole path, leaf included.
        dest_abs="$(cd "$dest" && pwd -P)"
    else
        dest_parent="$(dirname "$dest")"
        if [[ ! -d "$dest_parent" ]]; then
            die "destination parent '$dest_parent' must exist before exporting"
        fi
        # A nonexistent leaf cannot be a symlink; its parent still needs
        # physical resolution for the in-repository check below.
        dest_abs="$(cd "$dest_parent" && pwd -P)/$(basename "$dest")"
    fi
    case "$dest_abs" in
        "$REPO_ROOT"|"$REPO_ROOT"/*)
            die "destination must live outside the source repository"
            ;;
    esac
    mkdir -p "$dest_abs"
    DEST="$dest_abs"
}

# load_tracked_paths <source-commit> fills TRACKED_PATHS from that
# commit's tree (`git ls-tree -r`), not the index and not whatever HEAD
# points at later: the archive exports one revision, so the expectation
# must read the same one — an index that disagrees (a staged deletion of
# a manifest-excluded file, say) must not skew stale-entry validation or
# the presence checks.
load_tracked_paths() {
    local source_commit="$1"
    local record meta path mode type_name
    TRACKED_PATHS=()
    while IFS= read -r -d '' record; do
        meta="${record%%$'\t'*}"
        path="${record#*$'\t'}"
        # shellcheck disable=SC2086 # ls-tree metadata is three whitespace-separated fields.
        set -- $meta
        mode="${1:-}"
        type_name="${2:-}"
        if [[ "$mode" == "160000" ]]; then
            # A gitlink has no contents in this repository for git
            # archive to export; failing loudly beats a silent gap.
            die "HEAD carries a submodule at $path; the export cannot include submodule contents — remove the submodule or extend the export script"
        fi
        case "$mode" in
            100644|100755|120000) ;;
            *) continue ;;
        esac
        if [[ "$type_name" != "blob" ]]; then
            continue
        fi
        TRACKED_PATHS+=("$path")
    done < <(git ls-tree -r -z "$source_commit")
}

extract_tree() {
    local archive="$1" dest="$2"
    tar -xf "$archive" -C "$dest"
}

# validate_manifest_covers_tracked fails when a manifest entry matches no
# tracked path (stale entry) — the O5 contract guarantees tracked
# entries in the source repo, and this re-check closes the window where
# the script runs against a tree that drifted from the manifest.
validate_manifest_covers_tracked() {
    local entry covered i j
    for ((i = 0; i < ${#EXCLUDE_PATHS[@]}; i++)); do
        entry="${EXCLUDE_PATHS[i]}"
        covered=false
        for ((j = 0; j < ${#TRACKED_PATHS[@]}; j++)); do
            if path_matches_entry "${TRACKED_PATHS[j]}" "$i"; then
                covered=true
                break
            fi
        done
        if [[ "$covered" == false ]]; then
            die "$MANIFEST_FILE entry '$entry' matches no tracked path (stale entry)"
        fi
    done
}

apply_exclusions() {
    local dest="$1" entry
    for entry in "${EXCLUDE_PATHS[@]}"; do
        rm -rf -- "${dest:?}/${entry%/}"
    done
}

# verify_export_tree fails when an excluded tracked path survives the
# export or a non-excluded tracked path goes missing (this is the
# export-ignore guard: `git archive` omits export-ignored files, and the
# index-derived expectation catches exactly that). It also records the
# exported file count for the summary and provenance. NUL-delimited
# find output keeps filenames with newlines intact.
verify_export_tree() {
    local dest="$1" path i
    EXPORTED_FILE_COUNT=0
    while IFS= read -r -d '' path; do
        path="${path#./}"
        [[ -n "$path" ]] || continue
        EXPORTED_FILE_COUNT=$((EXPORTED_FILE_COUNT + 1))
    done < <(cd "$dest" && find . \( -type f -o -type l \) -print0)

    if (( EXPORTED_FILE_COUNT == 0 )); then
        die "the export holds no files"
    fi

    for ((i = 0; i < ${#TRACKED_PATHS[@]}; i++)); do
        path="${TRACKED_PATHS[i]}"
        if is_excluded "$path"; then
            if [[ -e "$dest/$path" || -L "$dest/$path" ]]; then
                die "excluded path survived the export: $path"
            fi
        elif [[ ! -e "$dest/$path" && ! -L "$dest/$path" ]]; then
            die "tracked path is missing from the export without being excluded (an export-ignore attribute would do exactly this): $path"
        fi
    done
}

# total_file_bytes prints the sum of the regular-file byte sizes under
# <dir>. Disk-usage approximations (du) vary by filesystem, and the
# provenance must stay deterministic; NUL-delimited find output keeps
# filenames with newlines intact.
total_file_bytes() {
    local dir="$1" file sum=0 size
    while IFS= read -r -d '' file; do
        file="${file#./}"
        [[ -n "$file" ]] || continue
        size="$(wc -c <"$dir/$file")"
        sum=$((sum + size))
    done < <(cd "$dir" && find . -type f -print0)
    printf '%s\n' "$sum"
}

readme_section() {
    cat <<'EOF'
## About this repository

Lit Ledger is published as open source under the MIT-0 license
(see [LICENSE](LICENSE)). This repository starts from a fresh single
commit: the development history before the open-source cutover stays
private ([ADR 0011](docs/adr/0011-open-source-cloud-split.md)). The API
contract lives in [docs/openapi.yaml](docs/openapi.yaml).

EOF
}

# insert_readme_section writes the fresh-repo section after the README's
# leading H1 line (swallowing the blank line that follows it, so the H2
# stays blank-line separated on both sides). A README without an H1 gets
# the section prepended.
insert_readme_section() {
    local dest="$1"
    local readme="$dest/README.md"
    local line h1_index=-1
    local -a lines=()

    if [[ ! -f "$readme" ]]; then
        die "README.md must exist in the source tree"
    fi
    while IFS= read -r line || [[ -n "$line" ]]; do
        lines+=("$line")
        if [[ "$line" == "# "* && "$h1_index" -eq -1 ]]; then
            h1_index=${#lines[@]}
        fi
    done <"$readme"

    if [[ "$h1_index" -ge 0 && "${lines[h1_index]:-}" == "" ]]; then
        h1_index=$((h1_index + 1))
    fi

    {
        if [[ "$h1_index" -eq -1 ]]; then
            readme_section
            printf '%s\n' "${lines[@]+"${lines[@]}"}"
        else
            printf '%s\n' "${lines[@]:0:$h1_index}"
            readme_section
            printf '%s\n' "${lines[@]:$h1_index}"
        fi
    } >"$readme.export"
    mv -f "$readme.export" "$readme"
}

# ---------------------------------------------------------------------------
# Provenance and the fresh repository
# ---------------------------------------------------------------------------

# json_escape_string prints <value> as the body of a JSON string
# literal: backslash, quote and control characters escaped, so manifest
# paths with quotes or stray bytes still produce valid JSON.
json_escape_string() {
    local value="$1" out="" i c ord
    for ((i = 0; i < ${#value}; i++)); do
        c="${value:i:1}"
        case "$c" in
            \\) out+="\\\\" ;;
            \") out+='\"' ;;
            $'\n') out+='\n' ;;
            $'\r') out+='\r' ;;
            $'\t') out+='\t' ;;
            *)
                printf -v ord '%d' "'$c"
                if (( ord < 32 )); then
                    printf -v c '\\u%04x' "$ord"
                fi
                out+="$c"
                ;;
        esac
    done
    printf '%s' "$out"
}

write_provenance() {
    local dest="$1" source_commit="$2" source_date="$3" byte_size="$4"
    local entry first=true list=""
    for entry in "${EXCLUDE_PATHS[@]}"; do
        if [[ "$first" == true ]]; then first=false; else list="$list,"; fi
        list="$list\"$(json_escape_string "$entry")\""
    done
    {
        printf '{\n'
        printf '  "schema": 1,\n'
        printf '  "sourceCommit": "%s",\n' "$source_commit"
        printf '  "sourceCommitDate": "%s",\n' "$source_date"
        printf '  "fileCount": %s,\n' "$EXPORTED_FILE_COUNT"
        printf '  "byteSize": %s,\n' "$byte_size"
        printf '  "manifestEntries": [%s],\n' "$list"
        printf '  "script": "scripts/export-public-tree.sh"\n'
        printf '}\n'
    } >"$dest/$PROVENANCE_FILE"
}

init_fresh_repo() {
    local dest="$1" source_commit="$2" source_date="$3"
    git -C "$dest" init --initial-branch=main >/dev/null
    # -f: the verified tree is whatever git archive extracted, including
    # tracked files that match ignore rules in the source repo; a plain
    # `git add -A` would silently drop them from the export commit.
    # The config-neutralization environment keeps clean filters and
    # line-ending conversion out of staging: the exported commit must
    # hold the extracted bytes, not a re-encoded copy of them.
    GIT_CONFIG_GLOBAL=/dev/null \
        GIT_CONFIG_SYSTEM=/dev/null \
        GIT_CONFIG_NOSYSTEM=1 \
        git -C "$dest" -c core.autocrlf=false -c core.hooksPath=/dev/null add -f -A
    GIT_CONFIG_GLOBAL=/dev/null \
        GIT_CONFIG_SYSTEM=/dev/null \
        GIT_CONFIG_NOSYSTEM=1 \
        GIT_AUTHOR_NAME="$EXPORT_IDENTITY_NAME" \
        GIT_AUTHOR_EMAIL="$EXPORT_IDENTITY_EMAIL" \
        GIT_AUTHOR_DATE="$source_date" \
        GIT_COMMITTER_NAME="$EXPORT_IDENTITY_NAME" \
        GIT_COMMITTER_EMAIL="$EXPORT_IDENTITY_EMAIL" \
        GIT_COMMITTER_DATE="$source_date" \
        git -C "$dest" -c core.hooksPath=/dev/null -c commit.gpgsign=false \
        commit -q -m "Lit Ledger public export

Fresh single-commit export of the source repository at $source_commit,
produced by scripts/export-public-tree.sh (ADR 0011)."
}

# verify_export_commit_tree <dest> <source-commit> proves the committed
# export tree carries the archived bytes: for every non-excluded source
# blob except README.md (the script rewrites its head section), the
# committed blob object id must equal the source blob object id. A
# clean filter or line-ending conversion that rewrote staged bytes
# changes the object id and fails the export here.
verify_export_commit_tree() {
    local dest="$1" source_commit="$2"
    local record meta path mode type_name oid src_oid src_path src_meta
    local -a SRC_OIDS=()
    local -a SRC_PATHS=()
    local i found=-1

    while IFS= read -r -d '' record; do
        src_meta="${record%%$'\t'*}"
        src_path="${record#*$'\t'}"
        # shellcheck disable=SC2086 # ls-tree metadata is three whitespace-separated fields.
        set -- $src_meta
        src_oid="${3:-}"
        if [[ -n "$src_oid" ]]; then
            SRC_OIDS+=("$src_oid")
            SRC_PATHS+=("$src_path")
        fi
    done < <(git ls-tree -r -z "$source_commit")

    for ((i = 0; i < ${#SRC_PATHS[@]}; i++)); do
        src_path="${SRC_PATHS[i]}"
        src_oid="${SRC_OIDS[i]}"
        if is_excluded "$src_path" || [[ "$src_path" == "README.md" ]]; then
            continue
        fi
        found=-1
        while IFS= read -r -d '' record; do
            src_meta="${record%%$'\t'*}"
            path="${record#*$'\t'}"
            if [[ "$path" == "$src_path" ]]; then
                # shellcheck disable=SC2086 # ls-tree metadata is three whitespace-separated fields.
                set -- $src_meta
                type_name="${2:-}"
                oid="${3:-}"
                if [[ "$type_name" == "blob" ]]; then
                    found=$oid
                fi
                break
            fi
        done < <(git -C "$dest" ls-tree -r -z HEAD -- "$src_path")
        if [[ "$found" == "-1" ]]; then
            die "the export commit is missing the archived blob for $src_path"
        fi
        if [[ "$found" != "$src_oid" ]]; then
            die "the export commit rewrote the archived bytes for $src_path (blob $src_oid became $found; staging applied a clean filter or line-ending conversion)"
        fi
    done
}

# ---------------------------------------------------------------------------
# Gate suite (--gates)
# ---------------------------------------------------------------------------

require_commands() {
    local cmd missing=""
    for cmd in bash basename cat dirname find git mkdir mktemp mv node npm go make rm sed tar wc; do
        if ! command -v "$cmd" >/dev/null 2>&1; then
            missing="$missing $cmd"
        fi
    done
    if [[ -n "$missing" ]]; then
        die "--gates needs these commands on PATH:$missing"
    fi
}

require_pinned_npm() {
    local want got
    want="$(sed -n 's/.*"packageManager": *"npm@\([^"]*\)".*/\1/p' package.json)"
    if [[ -z "$want" ]]; then
        die "package.json must pin packageManager for the export gates"
    fi
    got="$(npm --version)"
    if [[ "$got" != "$want" ]]; then
        die "npm $want must be first on PATH for the export gates (found $got); prefix the invocation with the npm PATH line from GOAL.md \"Devcontainer setup\""
    fi
}

require_go_toolchain() {
    local want got
    want="$(sed -n 's/^toolchain //p' go.mod)"
    if [[ -z "$want" ]]; then
        return 0
    fi
    # Compare the ACTIVE compiler version, not the GOTOOLCHAIN setting:
    # a pinned GOROOT with GOTOOLCHAIN=auto selects the right toolchain
    # while go env GOTOOLCHAIN still reports auto.
    got="$(go env GOVERSION)"
    if [[ "$got" != "$want" ]]; then
        die "the go.mod toolchain $want must be selected for the export gates (go env GOVERSION is $got); prefix the invocation with the GOTOOLCHAIN/GOROOT lines from GOAL.md \"Devcontainer setup\""
    fi
}

run_gate() {
    local name="$1" index="$2" total="$3"
    shift 3
    echo ""
    echo "=== export gate $index/$total: $name ==="
    if ! "$@"; then
        echo "" >&2
        echo "export-public-tree: gate failed: $name" >&2
        exit 1
    fi
    echo "=== export gate $index/$total passed: $name ==="
}

DOCKER_GATE_RAN=false

# run_docker_gate <index> <total>: builds the production Docker image
# from the export directory (O6b, #373) through the shared builder
# script. The devcontainer has no Docker daemon, so a missing docker is
# an explicit, recorded skip: the gate exists for Docker-equipped runs,
# and CI's export-verification job runs it on every CI event. A docker
# that is present but broken fails the gate like any other tool failure.
run_docker_gate() {
    local index="$1" total="$2"
    echo ""
    echo "=== export gate $index/$total: Docker image build ==="
    if ! command -v docker >/dev/null 2>&1; then
        echo "=== export gate $index/$total SKIPPED: docker is not on PATH; CI's export-verification job runs this gate ==="
        return 0
    fi
    if ! "$SCRIPT_DIR/build-export-docker-image.sh" "$DEST"; then
        echo "" >&2
        echo "export-public-tree: gate failed: Docker image build" >&2
        exit 1
    fi
    DOCKER_GATE_RAN=true
    echo "=== export gate $index/$total passed: Docker image build ==="
}

run_gates() {
    local dest="$1"
    cd "$dest"

    require_commands
    require_pinned_npm
    require_go_toolchain
    export "$EXPORT_ENV_VAR=1"

    echo "Export gates run in $dest with $EXPORT_ENV_VAR=1"

    run_gate "Node workspace install" 1 6 npm ci
    run_gate "secret scan (O2)" 2 6 node scripts/scan-secrets.mjs --dir=.
    run_gate "api-client contract" 3 6 npm run check:api-client
    run_gate "dependency license gate (O1)" 4 6 node scripts/check-licenses.mjs
    run_gate "agent workflow checks" 5 6 make agent-workflow-checks
    run_docker_gate 6 6

    echo ""
    if [[ "$DOCKER_GATE_RAN" == true ]]; then
        echo "PASS: all 6 export gates passed in $dest"
    else
        echo "PASS: 5 export gates passed in $dest; the Docker image build gate was SKIPPED (no docker on PATH) — CI's export-verification job runs it"
    fi
}

# ---------------------------------------------------------------------------
# Main
# ---------------------------------------------------------------------------

parse_args "$@"
validate_dest "$DEST"

# One revision for the whole export: the archive, the tracked-path
# listing, the manifest, and the provenance all read the same commit,
# no matter where HEAD points later.
source_commit="$(git rev-parse HEAD)"

archive_dir="$(mktemp -d)"
archive="$archive_dir/export.tar"
git archive --format=tar --output="$archive" "$source_commit"
load_tracked_paths "$source_commit"

# The manifest comes from the same revision: the export represents that
# tree and its claimed source, so working-tree edits to the manifest
# must not change what the builder excludes.
manifest_head="$archive_dir/$MANIFEST_FILE"
if ! git show "$source_commit:$MANIFEST_FILE" >"$manifest_head" 2>/dev/null; then
    die "$MANIFEST_FILE must be tracked in the exported revision"
fi
parse_manifest "$manifest_head"
validate_manifest_covers_tracked

extract_tree "$archive" "$DEST"
apply_exclusions "$DEST"
verify_export_tree "$DEST"
insert_readme_section "$DEST"

source_date="$(git show -s --format=%cI "$source_commit")"
byte_size="$(total_file_bytes "$DEST")"
write_provenance "$DEST" "$source_commit" "$source_date" "$byte_size"
init_fresh_repo "$DEST" "$source_commit" "$source_date"
verify_export_commit_tree "$DEST" "$source_commit"
rm -rf -- "$archive_dir"

echo "Export complete: $DEST"
echo "  files: $EXPORTED_FILE_COUNT"
echo "  bytes: $byte_size"
echo "  excluded: ${EXCLUDE_PATHS[*]}"
echo "  source: $source_commit"

if [[ "$RUN_GATES" == true ]]; then
    run_gates "$DEST"
fi
