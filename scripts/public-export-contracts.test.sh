#!/usr/bin/env bash
set -euo pipefail

# Public-export tree contracts (Focus item O5, #370; export consumer O6,
# #373; decision ADR 0011).
#
# The public repo starts from a fresh single commit of a verified export,
# so the tracked tree IS the public tree. Two contracts keep it
# reviewable:
#
# 1. Large-file gate. Every tracked file over 1 MiB (1048576 bytes; the
#    "1 MB" of the O5 gate) must appear in the reviewed allowlist
#    `scripts/large-file-allowlist.txt` with a reason. Failure mode this
#    guards against: compiled binaries and other large blobs drifting
#    into the index, bloating every clone and the export. The 11.4 MB
#    `supervisor` ELF binary at the repo root was tracked exactly this
#    way (ADR 0011 baseline) and is untracked by O5.
#
# 2. Exclusion-manifest gate. `public-export.manifest` lists every
#    internal path excluded from the public tree, each with a reason;
#    O6's export script consumes it. The manifest must be well-formed,
#    sorted, duplicate-free, free of stale entries, and must cover every
#    tracked path in the internal-path policy below. Failure modes this
#    guards against: an internal path silently reclassified as public,
#    and manifest drift from the tree (stale or incomplete entries).
#
#    Context: the gate runs in the source repo and inside a built export.
#    `.public-export.json` (written by scripts/export-public-tree.sh)
#    selects the export context, where the policy inverts: a manifest
#    entry that IS tracked means an internal path leaked into the public
#    tree, so the gate fails.
#
# Sizes and tracked-ness come from the git index (`git ls-files -s` plus
# `git cat-file --batch-check`), not the worktree, so the check measures
# tracked bytes even when a file is modified or deleted locally. This
# pair needs no recent-git placeholder support: `ls-files -s` and
# `--batch-check` predate the 2.x line, and the parser fails closed on
# any unexpected output.
#
# Behavior fixtures live in scripts/public-export-contracts-unit.test.sh.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

readonly MAX_TRACKED_FILE_BYTES=1048576
readonly MANIFEST_FILE="public-export.manifest"
readonly ALLOWLIST_FILE="scripts/large-file-allowlist.txt"
# scripts/export-public-tree.sh writes this file into every export it
# builds (O6a, #373). Its presence flips the manifest gate from source
# context (entries must be tracked) to export context (entries must NOT
# be tracked: the manifest's whole point is that these paths stay out).
readonly PROVENANCE_FILE=".public-export.json"

# Internal-path policy (ADR 0011: the private repo holds internal plans
# and agent session logs; GOAL.md and FUTURE-EVOLUTION.md are internal
# rules and notes). Every policy path with tracked content MUST be
# covered by a manifest entry. A new internal path belongs both here and
# in public-export.manifest.
readonly -a INTERNAL_EXPORT_PATHS=(
    "GOAL.md"
    "PLAN.md"
    "FUTURE-EVOLUTION.md"
    "progress/"
)

contract_init "public-export tree contracts"

# ---------------------------------------------------------------------------
# Index listing
# ---------------------------------------------------------------------------

# TRACKED_PATHS and TRACKED_SIZES are parallel arrays: TRACKED_SIZES[i] is
# the index blob size in bytes of TRACKED_PATHS[i]. Plain indexed arrays
# keep the script Bash 3.2-compatible (no `declare -A`), matching the
# repo's guardrail-shell portability rule; lookups are O(n) scans over a
# few-thousand-entry listing, which is fast enough for the handful of
# lookups this contract performs.
TRACKED_PATHS=()
TRACKED_SIZES=()

load_tracked_sizes() {
    local listing_file shas_file sizes_file listing_stderr sizes_stderr
    local record meta sha stage path rc=0
    local out_line out_sha out_type out_size
    local had_error=false
    local i
    local -a SHAS=()
    local -a PATHS=()
    local -a SIZE_LINES=()

    if ! contract_assign_temp_file listing_file \
        "tracked-file listing temp file must be creatable" \
        "$REPO_ROOT" \
        "tempfile"; then
        contract_finish
    fi
    if ! contract_assign_temp_file shas_file \
        "tracked-object id temp file must be creatable" \
        "$REPO_ROOT" \
        "tempfile"; then
        rm -f "$listing_file"
        contract_finish
    fi
    if ! contract_assign_temp_file sizes_file \
        "tracked-object size temp file must be creatable" \
        "$REPO_ROOT" \
        "tempfile"; then
        rm -f "$listing_file" "$shas_file"
        contract_finish
    fi
    if ! contract_assign_temp_file listing_stderr \
        "tracked-file listing stderr temp file must be creatable" \
        "$REPO_ROOT" \
        "tempfile"; then
        rm -f "$listing_file" "$shas_file" "$sizes_file"
        contract_finish
    fi
    if ! contract_assign_temp_file sizes_stderr \
        "tracked-object size stderr temp file must be creatable" \
        "$REPO_ROOT" \
        "tempfile"; then
        rm -f "$listing_file" "$shas_file" "$sizes_file" "$listing_stderr"
        contract_finish
    fi

    set +e
    git ls-files -s -z >"$listing_file" 2>"$listing_stderr"
    rc=$?
    set -e
    if (( rc != 0 )); then
        contract_record_failure \
            "git ls-files -s must list tracked files" \
            "$REPO_ROOT" \
            "git-error" \
            "exit=${rc} stderr=$(head -n1 "$listing_stderr")"
        rm -f "$listing_file" "$shas_file" "$sizes_file" "$listing_stderr" "$sizes_stderr"
        contract_finish
    fi
    rm -f "$listing_stderr"

    # Pass 1: collect stage-0 object ids and paths in index order. The
    # loop only touches the listing through stdin (SC2094).
    set +e
    while IFS= read -r -d '' record; do
        meta="${record%%$'\t'*}"
        path="${record#*$'\t'}"
        # shellcheck disable=SC2086 # git ls-files metadata is three whitespace-separated fields.
        set -- $meta
        sha="${2:-}"
        stage="${3:-}"
        if [[ "$stage" != "0" ]]; then
            continue
        fi
        if [[ -z "$path" ]]; then
            contract_record_failure \
                "tracked-file listing must carry a path for every size" \
                "$REPO_ROOT" \
                "git-output" \
                "${sha}"
            had_error=true
            break
        fi
        SHAS+=("$sha")
        PATHS+=("$path")
    done <"$listing_file"
    set -e
    rm -f "$listing_file"
    if [[ "$had_error" == true ]]; then
        rm -f "$shas_file" "$sizes_file" "$sizes_stderr"
        contract_finish
    fi

    if [[ ${#SHAS[@]} -eq 0 ]]; then
        rm -f "$shas_file" "$sizes_file" "$sizes_stderr"
        return 0
    fi

    # Pass 2: measure every blob in one batch. `git cat-file
    # --batch-check` echoes the object ids in input order, so SIZE_LINES
    # lines up with SHAS/PATHS by index; the pairing loop verifies the
    # echoed id before trusting the size.
    set +e
    printf '%s\n' "${SHAS[@]}" >"$shas_file"
    git cat-file --batch-check <"$shas_file" >"$sizes_file" 2>"$sizes_stderr"
    rc=$?
    set -e
    if (( rc != 0 )); then
        contract_record_failure \
            "git cat-file --batch-check must report tracked blob sizes" \
            "$REPO_ROOT" \
            "git-error" \
            "exit=${rc} stderr=$(head -n1 "$sizes_stderr")"
        rm -f "$shas_file" "$sizes_file" "$sizes_stderr"
        contract_finish
    fi
    rm -f "$shas_file" "$sizes_stderr"

    while IFS= read -r out_line; do
        SIZE_LINES+=("$out_line")
    done <"$sizes_file"
    rm -f "$sizes_file"

    for ((i = 0; i < ${#PATHS[@]}; i++)); do
        out_line="${SIZE_LINES[i]:-}"
        # shellcheck disable=SC2086 # batch-check output is three whitespace-separated fields.
        set -- $out_line
        out_sha="${1:-}"
        out_type="${2:-}"
        out_size="${3:-}"
        if [[ "$out_sha" != "${SHAS[i]}" ]]; then
            contract_record_failure \
                "cat-file output order must match the index listing" \
                "$REPO_ROOT" \
                "git-output" \
                "expected ${SHAS[i]} got ${out_sha:-<empty>}"
            had_error=true
            break
        fi
        if [[ "$out_type" == "missing" ]]; then
            contract_record_failure \
                "every index entry must resolve to an object in the store" \
                "$REPO_ROOT" \
                "git-output" \
                "${PATHS[i]} (${out_sha})"
            had_error=true
            break
        fi
        # Gitlinks (mode 160000) and other non-blob entries have no blob
        # bytes to bound; they are not tracked files for this gate.
        if [[ "$out_type" != "blob" ]]; then
            continue
        fi
        if [[ ! "$out_size" =~ ^[0-9]+$ ]]; then
            # Fail closed instead of comparing garbage numerically.
            contract_record_failure \
                "tracked-file size must be numeric" \
                "$REPO_ROOT" \
                "git-output" \
                "${PATHS[i]} (${out_line})"
            had_error=true
            break
        fi
        TRACKED_PATHS+=("${PATHS[i]}")
        TRACKED_SIZES+=("$out_size")
    done
    if [[ "$had_error" == true ]]; then
        contract_finish
    fi
}

# tracked_size_of prints the index blob size for an exactly tracked path
# and returns 1 when the path is not tracked.
tracked_size_of() {
    local needle="$1" i
    for ((i = 0; i < ${#TRACKED_PATHS[@]}; i++)); do
        if [[ "${TRACKED_PATHS[i]}" == "$needle" ]]; then
            printf '%s' "${TRACKED_SIZES[i]}"
            return 0
        fi
    done
    return 1
}

# is_tracked returns 0 when the path is tracked as a file (exact match)
# or, for a directory entry with a trailing slash, when at least one
# tracked path lives under it.
is_tracked() {
    local entry="$1" i
    if [[ "$entry" == */ ]]; then
        for ((i = 0; i < ${#TRACKED_PATHS[@]}; i++)); do
            if [[ "${TRACKED_PATHS[i]}" == "$entry"* ]]; then
                return 0
            fi
        done
        return 1
    fi
    tracked_size_of "$entry" >/dev/null
}

# ---------------------------------------------------------------------------
# Block-format entry parsing (shared by manifest and allowlist)
# ---------------------------------------------------------------------------
#
# Format:
#   <path>
#       <reason line(s)>
#
# Blank lines and lines starting with '#' are ignored. A path line starts
# at column 0; every following indented, non-empty line contributes a
# reason. Parsed paths land in PARSED_PATHS in file order; format
# violations record structured failures and increment PARSE_ERRORS.

PARSED_PATHS=()
PARSE_ERRORS=0

trim_outer_whitespace() {
    local value="$1"
    value="${value#"${value%%[![:space:]]*}"}"
    value="${value%"${value##*[![:space:]]}"}"
    printf '%s' "$value"
}

parse_block_entries() {
    local file="$1" label="$2"
    local line reason_body
    local current_path="" has_reason=false
    local raw_lines=()

    PARSED_PATHS=()
    PARSE_ERRORS=0

    if [[ ! -f "$file" ]]; then
        contract_record_failure \
            "${label} must exist" \
            "$file" \
            "status" \
            "missing"
        PARSE_ERRORS=$((PARSE_ERRORS + 1))
        return 0
    fi

    # Read first, process second: the stdin redirect must not share a
    # pipeline with any other reference to the file (SC2094).
    while IFS= read -r line || [[ -n "$line" ]]; do
        raw_lines+=("$line")
    done <"$file"

    for line in "${raw_lines[@]+"${raw_lines[@]}"}"; do
        line="${line%$'\r'}"
        if [[ -z "$line" || "$line" == "#"* ]]; then
            continue
        fi
        if [[ "$line" == [[:space:]]* ]]; then
            reason_body="$(trim_outer_whitespace "${line#"${line%%[![:space:]]*}"}")"
            if [[ -z "$current_path" ]]; then
                contract_record_failure \
                    "${label} reason lines must follow a path line" \
                    "$file" \
                    "orphan-reason" \
                    "${reason_body}"
                PARSE_ERRORS=$((PARSE_ERRORS + 1))
                continue
            fi
            if [[ -n "$reason_body" ]]; then
                has_reason=true
            fi
            continue
        fi

        # Path line: close out the previous entry first.
        if [[ -n "$current_path" && "$has_reason" == false ]]; then
            contract_record_failure \
                "${label} entry must carry at least one indented reason line" \
                "$file" \
                "missing-reason" \
                "${current_path}"
            PARSE_ERRORS=$((PARSE_ERRORS + 1))
        fi
        current_path="$(trim_outer_whitespace "$line")"
        has_reason=false
        if [[ -z "$current_path" ]]; then
            contract_record_failure \
                "${label} path lines must name a path" \
                "$file" \
                "empty-path" \
                "${line}"
            PARSE_ERRORS=$((PARSE_ERRORS + 1))
            current_path=""
            continue
        fi
        if [[ "$current_path" == /* || "$current_path" == *".."* ]]; then
            contract_record_failure \
                "${label} entries must be repo-relative and must not contain '..'" \
                "$file" \
                "invalid-path" \
                "${current_path}"
            PARSE_ERRORS=$((PARSE_ERRORS + 1))
            current_path=""
            continue
        fi
        PARSED_PATHS+=("$current_path")
    done

    if [[ -n "$current_path" && "$has_reason" == false ]]; then
        contract_record_failure \
            "${label} entry must carry at least one indented reason line" \
            "$file" \
            "missing-reason" \
            "${current_path}"
        PARSE_ERRORS=$((PARSE_ERRORS + 1))
    fi
}

# assert_sorted_and_unique records structured failures unless the
# PARSED_PATHS array is sorted (C locale) and duplicate-free.
assert_sorted_and_unique() {
    local file="$1" label="$2"
    local expected duplicates
    if [[ ${#PARSED_PATHS[@]} -eq 0 ]]; then
        return 0
    fi
    expected="$(printf '%s\n' "${PARSED_PATHS[@]}" | LC_ALL=C sort)"
    if [[ "$expected" != "$(printf '%s\n' "${PARSED_PATHS[@]}")" ]]; then
        contract_record_failure \
            "${label} entries must be sorted (C locale)" \
            "$file" \
            "unsorted" \
            "$(printf '%s ' "${PARSED_PATHS[@]}")"
    fi
    duplicates="$(printf '%s\n' "${PARSED_PATHS[@]}" | LC_ALL=C sort | uniq -d)"
    if [[ -n "$duplicates" ]]; then
        contract_record_failure \
            "${label} entries must be duplicate-free" \
            "$file" \
            "duplicate" \
            "${duplicates//$'\n'/, }"
    fi
}

# ---------------------------------------------------------------------------
# Manifest gate
# ---------------------------------------------------------------------------

# json_escape_like_writer escapes a string exactly as the export
# script's json_escape_string does, so the manifestEntries comparison
# below compares the escaped domain on both sides.
json_escape_like_writer() {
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

# provenance_context_status classifies .public-export.json for the
# manifest gate:
#   absent     no provenance file (the source repository's normal state)
#   untracked  the file exists but is not in the index; untracked state
#              cannot flip a CI-run gate, so this stays source context
#   malformed  the file is not valid JSON or carries no manifestEntries
#   drift      manifestEntries disagrees with public-export.manifest
#   export     tracked, valid, and consistent: run the export-context rule
PROVENANCE_CONTEXT="absent"

provenance_context_status() {
    local line actual expected entry first=true
    PROVENANCE_CONTEXT="absent"
    if [[ ! -f "$PROVENANCE_FILE" ]]; then
        return 0
    fi
    if ! git ls-files --error-unmatch "$PROVENANCE_FILE" >/dev/null 2>&1; then
        PROVENANCE_CONTEXT="untracked"
        return 0
    fi
    # A tracked provenance file must be valid JSON with the structure
    # the writer always emits (schema 1, 40-hex sourceCommit, positive
    # integer fileCount) before any of its content can flip the gate: a
    # hand-planted file that only looks like the writer's output stays
    # source context.
    if ! command -v node >/dev/null 2>&1; then
        contract_record_failure \
            "node must be available to validate $PROVENANCE_FILE" \
            "$PROVENANCE_FILE" \
            "missing-tool" \
            "node not found on PATH"
        PARSE_ERRORS=$((PARSE_ERRORS + 1))
        PROVENANCE_CONTEXT="malformed"
        return 0
    fi
    if ! node -e 'const p = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")); const hex40 = /^[0-9a-f]{40}$/.test(String(p?.sourceCommit ?? "")); process.exit(p && typeof p === "object" && !Array.isArray(p) && p.schema === 1 && hex40 && Number.isInteger(p.fileCount) && p.fileCount > 0 ? 0 : 1);' \
        "$PROVENANCE_FILE" >/dev/null 2>&1; then
        PROVENANCE_CONTEXT="malformed"
        return 0
    fi
    line="$(sed -n 's/^  "manifestEntries": \[\(.*\)\],$/\1/p' "$PROVENANCE_FILE")"
    if [[ -z "$line" ]]; then
        PROVENANCE_CONTEXT="malformed"
        return 0
    fi
    actual="$line"
    expected=""
    for entry in "${PARSED_PATHS[@]+"${PARSED_PATHS[@]}"}"; do
        if [[ "$first" == true ]]; then first=false; else expected="$expected,"; fi
        expected="$expected\"$(json_escape_like_writer "$entry")\""
    done
    if [[ "$actual" != "$expected" ]]; then
        PROVENANCE_CONTEXT="drift"
        return 0
    fi
    PROVENANCE_CONTEXT="export"
}

check_manifest() {
    local entry policy covered
    local export_context=false
    parse_block_entries "$MANIFEST_FILE" "public-export manifest"
    assert_sorted_and_unique "$MANIFEST_FILE" "public-export manifest"
    MANIFEST_ENTRY_COUNT=${#PARSED_PATHS[@]}

    # The provenance file alone cannot flip the gate: export context
    # needs BOTH the trusted gate-runner signal (the export script sets
    # LIT_LEDGER_PUBLIC_EXPORT=1 for its in-export suite; a post-cutover
    # repo sets it for its own CI) AND a tracked, valid, self-consistent
    # provenance file. User-controlled file content without the signal
    # stays source context, so stale-entry validation keeps firing.
    provenance_context_status
    case "$PROVENANCE_CONTEXT" in
        export)
            if [[ "${LIT_LEDGER_PUBLIC_EXPORT:-}" == "1" ]]; then
                export_context=true
            fi
            ;;
        drift)
            contract_record_failure \
                "provenance manifestEntries must match $MANIFEST_FILE exactly" \
                "$PROVENANCE_FILE" \
                "manifest-drift" \
                "export context refused"
            ;;
        absent|untracked|malformed)
            # Source context: fall through with the tracked-entries rule.
            ;;
    esac

    if [[ "$export_context" == true ]]; then
        # Inside an export the manifest entries must be absent from the
        # tree: a tracked entry means an internal path leaked into the
        # public tree after the cutover.
        for entry in "${PARSED_PATHS[@]+"${PARSED_PATHS[@]}"}"; do
            if is_tracked "$entry"; then
                contract_record_failure \
                    "internal path must not be tracked inside a public export" \
                    "$MANIFEST_FILE" \
                    "tracked-in-export" \
                    "${entry}"
            fi
        done
    else
        # Every entry must resolve to tracked content; otherwise it is
        # stale.
        for entry in "${PARSED_PATHS[@]+"${PARSED_PATHS[@]}"}"; do
            if ! is_tracked "$entry"; then
                contract_record_failure \
                    "manifest entry must resolve to tracked content (stale entry)" \
                    "$MANIFEST_FILE" \
                    "stale-entry" \
                    "${entry}"
            fi
        done
    fi

    # Every tracked policy path must be covered by an entry: either the
    # identical path or a directory entry whose prefix contains it.
    for policy in "${INTERNAL_EXPORT_PATHS[@]}"; do
        if ! is_tracked "$policy"; then
            continue
        fi
        covered=false
        for entry in "${PARSED_PATHS[@]+"${PARSED_PATHS[@]}"}"; do
            if [[ "$entry" == "$policy" ]]; then
                covered=true
                break
            fi
            if [[ "$entry" == */ && "$policy" == "$entry"* ]]; then
                covered=true
                break
            fi
        done
        if [[ "$covered" == false ]]; then
            contract_record_failure \
                "manifest must cover every tracked internal path (policy)" \
                "$MANIFEST_FILE" \
                "internal-path-uncovered" \
                "${policy}"
        fi
    done
    unset entry policy covered candidate found
}

# ---------------------------------------------------------------------------
# Large-file gate
# ---------------------------------------------------------------------------

ALLOWLISTED_PATHS=()

# is_allowlisted returns 0 when the exact path carries a reviewed
# allowlist entry.
is_allowlisted() {
    local needle="$1" i
    for ((i = 0; i < ${#ALLOWLISTED_PATHS[@]}; i++)); do
        if [[ "${ALLOWLISTED_PATHS[i]}" == "$needle" ]]; then
            return 0
        fi
    done
    return 1
}

check_large_files() {
    local path size entry entry_size over_threshold_count=0
    local i

    parse_block_entries "$ALLOWLIST_FILE" "large-file allowlist"
    assert_sorted_and_unique "$ALLOWLIST_FILE" "large-file allowlist"

    for entry in "${PARSED_PATHS[@]+"${PARSED_PATHS[@]}"}"; do
        if [[ "$entry" == */ ]]; then
            contract_record_failure \
                "large-file allowlist entries must name exact files, not directories" \
                "$ALLOWLIST_FILE" \
                "invalid-path" \
                "${entry}"
            continue
        fi
        if ! entry_size="$(tracked_size_of "$entry")"; then
            contract_record_failure \
                "allowlist entry must resolve to tracked content (stale entry)" \
                "$ALLOWLIST_FILE" \
                "stale-entry" \
                "${entry}"
            continue
        fi
        if (( entry_size <= MAX_TRACKED_FILE_BYTES )); then
            contract_record_failure \
                "allowlist entry must point at a tracked file over the threshold (stale entry)" \
                "$ALLOWLIST_FILE" \
                "stale-entry" \
                "${entry} (${entry_size} bytes)"
            continue
        fi
        ALLOWLISTED_PATHS+=("$entry")
    done

    for ((i = 0; i < ${#TRACKED_PATHS[@]}; i++)); do
        path="${TRACKED_PATHS[i]}"
        size="${TRACKED_SIZES[i]}"
        (( size > MAX_TRACKED_FILE_BYTES )) || continue
        over_threshold_count=$((over_threshold_count + 1))
        if ! is_allowlisted "$path"; then
            contract_record_failure \
                "tracked file over 1 MiB must be on the reviewed large-file allowlist (or untracked)" \
                "$path" \
                "large-file" \
                "${size} bytes"
        fi
    done

    echo "Large-file diagnostics: tracked=${#TRACKED_PATHS[@]} over-threshold=${over_threshold_count} allowlisted=${#ALLOWLISTED_PATHS[@]} manifest-entries=${MANIFEST_ENTRY_COUNT}"
    unset path size entry entry_size over_threshold_count i
}

MANIFEST_ENTRY_COUNT=0

# ---------------------------------------------------------------------------
# Run
# ---------------------------------------------------------------------------

load_tracked_sizes
check_manifest
check_large_files

if (( PARSE_ERRORS > 0 )) || (( ${#CONTRACT_FAILURES[@]} > 0 )); then
    contract_finish
fi

echo "PASS: public-export tree contracts hold (large-file allowlist + exclusion manifest)"
contract_finish
