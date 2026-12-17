#!/usr/bin/env bash
set -euo pipefail

# publish-public-repo.sh — scripted zero-touch cutover to the public repo
# (Focus item O7, #376; decision ADR 0011).
#
# One idempotent, dry-run-by-default script carries the whole cutover:
#
#   1. export        build the verified public export tree
#                    (scripts/export-public-tree.sh, O6) from the merged
#                    main HEAD — before anything destructive, so a failed
#                    export aborts the cutover with no repo touched.
#   2. rename        PATCH the source repo to `lit-ledger-archive`.
#   3. create        POST the public `lit-ledger` org repo with the
#                    description, homepage `https://litledger.io`, topics,
#                    and squash-only merge settings.
#   4. pvr           PUT private vulnerability reporting and verify
#                    GET returns {"enabled":true}. This runs before any
#                    file is pushed: the endpoint 404s while the repo is
#                    private (checked 2026-12-05, #376), and SECURITY.md /
#                    CODE_OF_CONDUCT.md (O3) route every report there.
#   5. security      secret scanning + push protection
#                    (PATCH security_and_analysis), Dependabot alerts
#                    (PUT vulnerability-alerts), Dependabot security
#                    updates (PUT automated-security-fixes); each verified
#                    with a read-back.
#   6. rulesets      replicate the live branch rulesets from the archive
#                    repo (the version-controlled `main-required-checks`
#                    plus the Copilot review ruleset), then re-apply the
#                    committed `.github/rulesets/main.json` through
#                    scripts/apply-rulesets.sh from inside the export, so
#                    the applied ruleset matches the tree the repo ships.
#                    Rulesets land BEFORE the push so the push-triggered
#                    ruleset-drift workflow is green on the first commit.
#   7. push          push only the export's `main` (one deterministic
#                    fresh commit) over HTTPS through gh's credential
#                    helper. No squash happens inside the old repo.
#   8. verify-ci     wait for `CI Success` on the pushed commit and fail
#                    unless it concludes success.
#   9. create-cloud  POST the private `lit-ledger-cloud` repo so the cloud
#                    issues have a transfer destination (C1 bootstraps it;
#                    the O7 gate needs zero open issues left in the
#                    archive).
#   10. transfer     move every open (non-PR) issue of the archive: the
#                    C-track cloud set to `lit-ledger-cloud`, everything
#                    else to the public repo; write the old→new number
#                    map (matched by exact title in the destination repos)
#                    to the --issue-map file.
#   11. archive      PATCH the archive repo read-only with a pointer
#                    description.
#   12. local        repoint local `origin` at the public repo (the URL is
#                    unchanged; the name now resolves to the new repo),
#                    fetch, and — only with --reset-local-main — reset the
#                    local main branch to the new public main.
#
# Dry-run (the default) performs NO network calls and NO mutating git
# calls: it prints the full plan, labeled `[dry-run] would`, exactly as
# it would execute it. Live state is re-read on every --apply run and
# completed work is skipped, so the script is safe to re-run after a
# partial failure:
#   - the export rebuilds deterministically from the same HEAD (the same
#     commit id), so a re-push is a no-op;
#   - an existing repo, an enabled feature, or a moved issue is detected
#     with a read-back and skipped;
#   - a run against the finished state (public repo live, archive
#     read-only, no open issues left) reports completion and exits 0
#     without touching anything.
#
# Caller requirements (see GOAL.md "Devcontainer setup"): GH_TOKEN from
# .env.local exported as the agent token, the npm version pinned in
# package.json first on PATH, and the go.mod toolchain selected — the
# script preflights the last two before the export runs its gates.
#
# Usage:
#   scripts/cutover/publish-public-repo.sh            # dry-run plan
#   scripts/cutover/publish-public-repo.sh --apply    # real cutover
#   scripts/cutover/publish-public-repo.sh --help

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# Physical resolution: the containment check on the export destination
# must compare against the real tree, not a symlinked path prefix.
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd -P)"
cd "$REPO_ROOT"

readonly ORG="Ambiguous-Interactive"
readonly SOURCE_REPO="$ORG/lit-ledger"
readonly ARCHIVE_REPO="$ORG/lit-ledger-archive"
readonly PUBLIC_REPO="$ORG/lit-ledger"
readonly PUBLIC_REPO_URL="https://github.com/$PUBLIC_REPO.git"
readonly CLOUD_REPO="$ORG/lit-ledger-cloud"

readonly PUBLIC_DESCRIPTION="Self-hosted library server and official apps for the books you control: browse, read, and sync reading progress over an open protocol (OPDS, KOSync). MIT-0."
readonly PUBLIC_HOMEPAGE="https://litledger.io"
readonly PUBLIC_TOPICS=(self-hosted library ebooks audiobooks opds kosync go react-native expo mit-license)
readonly ARCHIVE_DESCRIPTION="Read-only archive of $SOURCE_REPO before the open-source cutover (ADR 0011); development continues at $PUBLIC_REPO_URL"
readonly CLOUD_DESCRIPTION="Private operations for library.litledger.io: infrastructure as code, deploy pipeline, runbooks, and internal planning (ADR 0011)."

# The C-track cloud issues transfer to lit-ledger-cloud; every other open
# issue moves to the public repo. Kept explicit and reviewed: a wrong
# destination is a manual un-move, and #376 names the split ("product and
# server issues to the public repo, cloud items to lit-ledger-cloud").
# 122  ops runbooks for the AWS deploy (cloud operations)
# 377  C1 create/bootstrap lit-ledger-cloud
# 378  C2 port the CDK app
# 380  C3 zero-downtime deploy pipeline
# 382  C4 go live at library.litledger.io
# 384  C5 backups, restore drill, budgets, alarms
# 386  C6 litledger.io docs and self-hosting site
# 390  C0 the cloud's own AWS deploy role
readonly CLOUD_ISSUES=(122 377 378 380 382 384 386 390)

die() {
    echo "publish-public-repo: $1" >&2
    exit 1
}

usage() {
    cat <<'EOF'
usage: scripts/cutover/publish-public-repo.sh [options]

  --apply              execute for real (default: dry-run — no network
                       calls, nothing changes; prints every action it
                       would take)
  --export-dest <dir>  build the export into <dir>
                       (default: <repo>/../lit-ledger-public-export;
                       must not exist or must be empty)
  --skip-gates         build the export without the verification gate
                       suite (default: run the gates; they need the npm
                       and go prefixes from GOAL.md "Devcontainer setup")
  --issue-map <file>   write the old→new issue-number map JSON here
                       (default: ./cutover-issue-map.json)
  --no-wait-ci         do not wait for CI Success on the public repo's
                       first commit (default: wait up to --ci-timeout-min)
  --ci-timeout-min <n> minutes to wait for CI Success (default: 45)
  --reset-local-main   after the cutover, reset the local main branch to
                       the new public main (destructive to local-only
                       commits; the default only prints the commands)
  -h, --help           show this help

Dry-run makes no network calls and changes nothing. --apply re-reads
live state at every phase and skips completed work, so it can be re-run
after a partial failure. Requires GH_TOKEN (the agent token from
.env.local), the npm version pinned in package.json first on PATH, and
the go.mod toolchain selected when the export gates are enabled.
EOF
}

# ---------------------------------------------------------------------------
# State
# ---------------------------------------------------------------------------

APPLY=false
EXPORT_DEST_DEFAULT="$(dirname "$REPO_ROOT")/lit-ledger-public-export"
EXPORT_DEST="$EXPORT_DEST_DEFAULT"
RUN_GATES=true
ISSUE_MAP_FILE="$(pwd)/cutover-issue-map.json"
WAIT_CI=true
CI_TIMEOUT_MIN=45
RESET_LOCAL_MAIN=false

# Fixed at apply time; empty during dry-run.
SOURCE_FULL_NAME=""
SOURCE_HEAD=""

log_action() {
    if [[ "$APPLY" == true ]]; then
        echo "[apply] $1"
    else
        echo "[dry-run] would: $1"
    fi
}

log_skip() {
    local reason="$1"
    if [[ "$APPLY" == true ]]; then
        echo "[apply] SKIP: $reason"
    else
        echo "[dry-run] would check and skip if done: $reason"
    fi
}

phase() {
    echo ""
    echo "=== phase: $1 ==="
}

# ---------------------------------------------------------------------------
# API and git helpers
# ---------------------------------------------------------------------------

# gh_get <path> [jq-filter]: a GET that fails closed. Prints the response
# (optionally filtered); a 4xx becomes a nonzero exit the caller decides
# how to handle.
gh_get() {
    local path="$1" filter="${2:-}"
    if [[ -n "$filter" ]]; then
        gh api "$path" --jq "$filter"
    else
        gh api "$path"
    fi
}

# gh_write <method> <path> [body-json]: record, then send. Stdin is
# detached when there is no body so a missing --input can never hang on
# an inherited stdin.
gh_write() {
    local method="$1" path="$2" body="${3:-}"
    echo "[api] $method $path"
    if [[ -n "$body" ]]; then
        gh api --method "$method" "$path" --input - <<<"$body" >/dev/null
    else
        gh api --method "$method" "$path" </dev/null >/dev/null
    fi
}

# repo_field <owner/repo> <jq-filter>: prints the field, or "absent" when
# the repo does not exist (404). Distinguishing absent from a real value
# keeps the create-or-verify decisions explicit.
repo_field() {
    local repo="$1" filter="$2" out
    if ! out="$(gh_get "repos/$repo" "$filter" 2>/dev/null)"; then
        echo "absent"
        return 0
    fi
    if [[ -z "$out" ]]; then
        out="absent"
    fi
    echo "$out"
}

# repo_name_if_real <owner/repo>: prints the repo's full_name, but only
# when GitHub serves the REQUESTED name. After the rename, a GET of the
# old name follows GitHub's redirect and returns the archive's identity —
# indistinguishable from the real repo without this check, and the
# create phase would then misread the archive as the public repo and skip
# its POST. A redirected (stale-name) response counts as absent.
repo_name_if_real() {
    local repo="$1" full_name
    full_name="$(repo_field "$repo" '.full_name')"
    if [[ "$full_name" == "$repo" ]]; then
        echo "$full_name"
    else
        echo "absent"
    fi
}

# cutover_is_complete: the end state of every phase — public repo live,
# archive read-only, zero open issues left to move. A re-run in this
# state must print that and exit 0 instead of re-renaming the public
# repo back to the archive name.
cutover_is_complete() {
    local public_state archive_archived open_issues
    public_state="$(repo_name_if_real "$PUBLIC_REPO")"
    [[ "$public_state" == "absent" ]] && return 1
    archive_archived="$(repo_field "$ARCHIVE_REPO" '.archived' 2>/dev/null || echo "absent")"
    [[ "$archive_archived" == "true" ]] || return 1
    open_issues="$(list_open_issues "$ARCHIVE_REPO" | wc -l | tr -d '[:space:]')"
    [[ "$open_issues" == "0" ]]
}

# list_open_issues <repo>: prints "<number>\t<title>" for every open,
# non-PR issue, across all pages. Pagination keys on the UNFILTERED page
# length — an intermediate page holding only pull requests must not end
# the walk — while the pull_request filter applies only to what is
# emitted.
list_open_issues() {
    local repo="$1" page=1 raw count
    while :
    do
        raw="$(gh_get "repos/$repo/issues?state=open&per_page=100&page=$page" '.')" || {
            # The endpoint 404s only for a missing repo; surface anything else.
            die "cannot list open issues of $repo"
        }
        count="$(jq 'length' <<<"$raw")"
        if (( count == 0 )); then
            break
        fi
        jq -r '[.[] | select(.pull_request == null) | (.number | tostring) + "\t" + .title] | .[]' <<<"$raw"
        page=$((page + 1))
    done
}

# title_to_number <repo> <title>: resolve an issue in <repo> by exact
# title across pages; prints nothing when absent. Fresh destination repos
# hold only transferred issues, so exact titles are unique — two matches
# mean duplicate titles and an ambiguous map, which fails loudly instead
# of pointing one entry at the wrong issue. The number is the first tab
# field and the title is the remainder, so titles that contain tabs still
# match exactly. Pagination keys on the UNFILTERED page length, like
# list_open_issues.
title_to_number() {
    local repo="$1" title="$2" page=1 raw count matches=0 found=""
    while :
    do
        raw="$(gh_get "repos/$repo/issues?state=open&per_page=100&page=$page" '.')" || return 0
        count="$(jq 'length' <<<"$raw")"
        if (( count == 0 )); then
            break
        fi
        local num found_title
        while IFS=$'\t' read -r num found_title; do
            if [[ -n "$num" && "$found_title" == "$title" ]]; then
                matches=$((matches + 1))
                found="$num"
            fi
        done < <(jq -r '[.[] | select(.pull_request == null) | (.number | tostring) + "\t" + .title] | .[]' <<<"$raw")
        page=$((page + 1))
    done
    if (( matches > 1 )); then
        die "title '$title' matches $matches issues in $repo; duplicate titles make the old→new map ambiguous"
    fi
    printf '%s\n' "$found"
}

git_https() {
    git \
        -c "url.https://github.com/.insteadOf=git@github.com:" \
        -c credential.helper= \
        -c 'credential.helper=!gh auth git-credential' \
        "$@"
}

# ---------------------------------------------------------------------------
# Preflight
# ---------------------------------------------------------------------------

require_commands() {
    local cmd missing=""
    for cmd in bash gh jq git node npm go tar dirname mktemp; do
        if ! command -v "$cmd" >/dev/null 2>&1; then
            missing="$missing $cmd"
        fi
    done
    [[ -z "$missing" ]] || die "missing required commands:$missing"
}

# check_toolchain_preflights mirrors the caller requirements the export
# gates enforce (export-public-tree.sh --gates), but runs them up front so
# a wrong npm or Go toolchain fails before any repo mutation.
check_toolchain_preflights() {
    local want got
    want="$(sed -n 's/.*"packageManager": *"npm@\([^"]*\)".*/\1/p' package.json)"
    got="$(npm --version)"
    [[ "$want" == "$got" ]] ||
        die "npm $want must be first on PATH for the export gates (found $got); prefix the invocation with the npm PATH line from GOAL.md \"Devcontainer setup\""
    want="$(sed -n 's/^toolchain //p' go.mod)"
    if [[ -z "$want" ]]; then
        return 0
    fi
    got="$(go env GOVERSION)"
    [[ "$want" == "$got" ]] ||
        die "the go.mod toolchain $want must be selected for the export gates (go env GOVERSION is $got); prefix the invocation with the GOTOOLCHAIN/GOROOT lines from GOAL.md \"Devcontainer setup\""
}

run_preflight() {
    phase "preflight"
    require_commands

    current_branch="$(git rev-parse --abbrev-ref HEAD)"
    [[ "$current_branch" == "main" ]] || die "the cutover runs from main (current branch: $current_branch)"

    if [[ "$APPLY" != true ]]; then
        echo "[dry-run] would require GH_TOKEN, admin on the source repo, and HEAD == the source repo's main"
        echo "[dry-run] would preflight the pinned npm and the go.mod toolchain before the export gates"
        return 0
    fi
    [[ -n "${GH_TOKEN:-}" ]] ||
        die "GH_TOKEN is empty; load the agent token first: set -a && . ./.env.local >/dev/null 2>&1 && set +a && export GH_TOKEN=\"\$GITHUB_PERSONAL_ACCESS_TOKEN\""

    # Accept either name as the resume context: a partial failure after the
    # rename re-enters through the archive name, and every later phase
    # reads live state, so the run continues instead of repeating step 1.
    # A GET of the fresh post-rename name follows GitHub's redirect to the
    # archive, so the identity comparison in repo_name_if_real is what
    # tells the two apart.
    SOURCE_FULL_NAME="$(repo_name_if_real "$SOURCE_REPO")"
    if [[ "$SOURCE_FULL_NAME" == "absent" ]]; then
        SOURCE_FULL_NAME="$(repo_name_if_real "$ARCHIVE_REPO")"
    fi
    case "$SOURCE_FULL_NAME" in
        "$SOURCE_REPO" | "$ARCHIVE_REPO") ;;
        *) die "cannot find the source repo at $SOURCE_REPO or $ARCHIVE_REPO (got: $SOURCE_FULL_NAME)" ;;
    esac
    echo "[apply] source repo: $SOURCE_FULL_NAME"

    if cutover_is_complete; then
        echo "[apply] the cutover is already complete: $PUBLIC_REPO is live, $ARCHIVE_REPO is archived, and no open issues remain"
        echo "[apply] nothing to do; exiting 0"
        exit 0
    fi

    local admin
    admin="$(repo_field "$SOURCE_FULL_NAME" '.permissions.admin')"
    [[ "$admin" == "true" ]] || die "the token lacks admin on $SOURCE_FULL_NAME (got: $admin); rename/rulesets/archive need it"

    local caller_login
    caller_login="$(gh_get 'user' '.login')"
    echo "[apply] acting as: $caller_login"

    # The export must be the merged main, not a stale local HEAD. Fetch
    # through the source repo's RESOLVED identity rather than origin: on
    # a resume after the rename, the origin URL names the new public repo
    # (or a redirect target), not the source, and comparing against its
    # main would fail or mislead.
    local fetched
    fetched="$(git_https fetch "https://github.com/$SOURCE_FULL_NAME.git" main && git rev-parse FETCH_HEAD)" ||
        die "cannot fetch $SOURCE_FULL_NAME main over HTTPS through gh's credential helper"
    SOURCE_HEAD="$(git rev-parse HEAD)"
    [[ "$SOURCE_HEAD" == "$fetched" ]] ||
        die "HEAD ($SOURCE_HEAD) != origin/main ($fetched); sync main before cutting over"

    if [[ "$RUN_GATES" == true ]]; then
        check_toolchain_preflights
        echo "[apply] toolchain preflights passed (npm and go match the pins)"
    fi
}

# ---------------------------------------------------------------------------
# Phase 1: the export (before anything destructive)
# ---------------------------------------------------------------------------

run_export() {
    phase "export: build the verified public export tree"
    local cmd="scripts/export-public-tree.sh $EXPORT_DEST"
    if [[ "$RUN_GATES" == true ]]; then
        cmd="$cmd --gates"
    fi
    log_action "$cmd"

    if [[ "$APPLY" != true ]]; then
        if [[ "$RUN_GATES" == true ]]; then
            echo "[dry-run] gates inside the export: npm ci, secret scan (O2), api-client contract, dependency license gate (O1), agent workflow checks, Docker image build (skipped without docker)"
        fi
        return 0
    fi

    if [[ -e "$EXPORT_DEST" ]] && [[ -n "$(ls -A "$EXPORT_DEST" 2>/dev/null)" ]]; then
        # A resume may reuse a completed export of the same HEAD: the
        # commit is deterministic, so a matching HEAD means the gates
        # already ran against this exact tree.
        if git -C "$EXPORT_DEST" rev-parse HEAD >/dev/null 2>&1 &&
            [[ "$(git -C "$EXPORT_DEST" rev-parse HEAD)" == "$SOURCE_HEAD" ]]; then
            echo "[apply] SKIP: $EXPORT_DEST already holds the export of $SOURCE_HEAD (gates ran there)"
            return 0
        fi
        die "export destination $EXPORT_DEST exists and is not empty; remove it or pass --export-dest"
    fi
    mkdir -p "$EXPORT_DEST"
    rmdir "$EXPORT_DEST"
    if [[ "$RUN_GATES" == true ]]; then
        bash "$SCRIPT_DIR/../export-public-tree.sh" "$EXPORT_DEST" --gates
    else
        bash "$SCRIPT_DIR/../export-public-tree.sh" "$EXPORT_DEST"
        # apply-rulesets.sh resolves the repo's `yaml` package from the
        # export tree; without the gate suite's npm ci there is none.
        if [[ ! -d "$EXPORT_DEST/node_modules" ]]; then
            echo "[apply] --skip-gates: running npm ci --ignore-scripts in the export for apply-rulesets.sh"
            (cd "$EXPORT_DEST" && npm ci --ignore-scripts)
        fi
    fi
    SOURCE_HEAD="$(git -C "$EXPORT_DEST" rev-parse HEAD)"
    echo "[apply] export commit: $SOURCE_HEAD"
}

# ---------------------------------------------------------------------------
# Phase 2: rename the source repo
# ---------------------------------------------------------------------------

run_rename() {
    phase "rename: $SOURCE_REPO -> $ARCHIVE_REPO"
    if [[ "$APPLY" != true ]]; then
        # The plan prints unconditionally; the live already-renamed check
        # runs on --apply only (dry-run makes no GitHub calls).
        log_action "PATCH /repos/$SOURCE_REPO {name: lit-ledger-archive, description: archive pointer}"
        return 0
    fi
    # Skip when the archive exists AND the lit-ledger name no longer
    # resolves to a real repository — that is the renamed state (a GET of
    # the old name follows GitHub's redirect to the archive, so
    # repo_name_if_real reports absent). If BOTH names resolve to real
    # repositories, decide by the lit-ledger branch's history: the new
    # public repo holds at most the single fresh export commit (zero
    # before the push), while the un-renamed source holds its long
    # private history — in which case the state is ambiguous and the run
    # fails closed instead of configuring the source as if it were the
    # public repo.
    if [[ "$(repo_name_if_real "$ARCHIVE_REPO")" != "absent" ]]; then
        if [[ "$(repo_name_if_real "$SOURCE_REPO")" != "absent" ]]; then
            # A commits read that fails on a repo that just verified as
            # real is GitHub's answer for an EMPTY repository (the created
            # public repo before its push) — that is the expected pre-push
            # resume state, i.e. zero commits.
            local commit_count
            commit_count="$(gh_get "repos/$SOURCE_REPO/commits?per_page=2&sha=main" 'length' 2>/dev/null || echo "0")"
            case "$commit_count" in
                0 | 1) log_skip "$SOURCE_REPO is already renamed to $ARCHIVE_REPO (the lit-ledger branch holds at most the fresh export commit)" ;;
                *) die "both $SOURCE_REPO and $ARCHIVE_REPO resolve to real repositories and the lit-ledger branch carries real history; the cutover state is ambiguous — rename $SOURCE_REPO manually or remove the stray archive name before rerunning" ;;
            esac
            return 0
        fi
        log_skip "$SOURCE_REPO is already renamed to $ARCHIVE_REPO"
        return 0
    fi
    log_action "PATCH /repos/$SOURCE_REPO {name: lit-ledger-archive, description: archive pointer}"
    [[ "$APPLY" == true ]] || return 0
    gh_write PATCH "repos/$SOURCE_REPO" \
        "{\"name\": \"lit-ledger-archive\", \"description\": $(jq -rn --arg d "$ARCHIVE_DESCRIPTION" '$d | tojson')}"
    # Read-back: the rename must be live before the create phase can
    # claim the freed name.
    local now
    now="$(repo_field "$ARCHIVE_REPO" '.full_name')"
    [[ "$now" == "$ARCHIVE_REPO" ]] || die "rename did not take effect (repo field: $now)"
}

# ---------------------------------------------------------------------------
# Phase 3: create the public repo
# ---------------------------------------------------------------------------

run_create_public() {
    phase "create: public $PUBLIC_REPO"
    local topics_json
    topics_json="$(jq -cn '$ARGS.positional' --args "${PUBLIC_TOPICS[@]}")"
    if [[ "$APPLY" != true ]]; then
        log_action "POST /orgs/$ORG/repos {name: lit-ledger, private: false, homepage: $PUBLIC_HOMEPAGE, squash-only, no auto_init}"
        log_action "PUT /repos/$PUBLIC_REPO/topics {names: $topics_json}"
        return 0
    fi
    local presence
    presence="$(repo_name_if_real "$PUBLIC_REPO")"
    if [[ "$presence" == "absent" ]]; then
        log_action "POST /orgs/$ORG/repos {name: lit-ledger, private: false, homepage: $PUBLIC_HOMEPAGE, squash-only, no auto_init}"
        log_action "PUT /repos/$PUBLIC_REPO/topics {names: $topics_json}"
        gh_write POST "orgs/$ORG/repos" "$(cat <<EOF
{
  "name": "lit-ledger",
  "description": $(jq -rn --arg d "$PUBLIC_DESCRIPTION" '$d | tojson'),
  "homepage": "$PUBLIC_HOMEPAGE",
  "private": false,
  "visibility": "public",
  "has_issues": true,
  "has_wiki": false,
  "has_projects": false,
  "auto_init": false,
  "allow_squash_merge": true,
  "allow_merge_commit": false,
  "allow_rebase_merge": false
}
EOF
)"
        gh_write PUT "repos/$PUBLIC_REPO/topics" "{\"names\": $topics_json}"
    else
        log_skip "$PUBLIC_REPO already exists"
    fi

    if [[ "$APPLY" == true ]]; then
        # Read-back, whether just created or pre-existing: the public repo
        # must really be public, unarchived, and squash-only before any
        # later phase trusts it.
        local fields
        fields="$(gh_get "repos/$PUBLIC_REPO" '[.visibility, .archived, .allow_squash_merge, .allow_merge_commit, .allow_rebase_merge, .homepage] | @tsv')"
        local -a parts=()
        # readarray -d splits on the exact delimiter, so empty @tsv fields
        # survive; IFS-based read would collapse consecutive tabs.
        readarray -t -d $'\t' parts <<<"$fields"
        local vis="${parts[0]:-}" archived="${parts[1]:-}" squash="${parts[2]:-}" merge="${parts[3]:-}" rebase="${parts[4]:-}" homepage="${parts[5]:-}"
        homepage="${homepage%$'\n'}"
        [[ "$vis" == "public" ]] || die "$PUBLIC_REPO is not public (visibility: $vis)"
        [[ "$archived" == "false" ]] || die "$PUBLIC_REPO is archived"
        [[ "$squash" == "true" && "$merge" == "false" && "$rebase" == "false" ]] ||
            die "$PUBLIC_REPO is not squash-only (squash=$squash merge=$merge rebase=$rebase)"
        [[ "$homepage" == "$PUBLIC_HOMEPAGE" ]] ||
            die "$PUBLIC_REPO homepage is $homepage, expected $PUBLIC_HOMEPAGE"
        echo "[apply] verified: public, unarchived, squash-only, homepage $PUBLIC_HOMEPAGE"
    fi
}

# ---------------------------------------------------------------------------
# Phase 4: private vulnerability reporting, before any push
# ---------------------------------------------------------------------------

run_pvr() {
    phase "pvr: private vulnerability reporting (before any push)"
    log_action "PUT /repos/$PUBLIC_REPO/private-vulnerability-reporting, then GET must return {\"enabled\":true}"
    if [[ "$APPLY" != true ]]; then
        echo "[dry-run] the push phase refuses to run unless this verification passed"
        return 0
    fi

    local enabled_now
    enabled_now="$(gh_get "repos/$PUBLIC_REPO/private-vulnerability-reporting" '.enabled' 2>/dev/null || echo "false")"
    if [[ "$enabled_now" != "true" ]]; then
        gh_write PUT "repos/$PUBLIC_REPO/private-vulnerability-reporting"
    else
        echo "[apply] SKIP: private vulnerability reporting already enabled"
    fi

    local verified="false"
    verified="$(gh_get "repos/$PUBLIC_REPO/private-vulnerability-reporting" '.enabled' 2>/dev/null || echo "false")"
    [[ "$verified" == "true" ]] ||
        die "private vulnerability reporting did not verify enabled (GET returned: $verified); refusing to push any file"
    echo "[apply] verified: {\"enabled\":true}"
}

# ---------------------------------------------------------------------------
# Phase 5: security features
# ---------------------------------------------------------------------------

run_security() {
    phase "security: secret scanning, push protection, Dependabot alerts and updates"
    log_action "PATCH /repos/$PUBLIC_REPO {security_and_analysis: {secret_scanning: enabled, secret_scanning_push_protection: enabled}}"
    log_action "PUT /repos/$PUBLIC_REPO/vulnerability-alerts (Dependabot alerts)"
    log_action "PUT /repos/$PUBLIC_REPO/automated-security-fixes (Dependabot security updates)"
    if [[ "$APPLY" != true ]]; then
        echo "[dry-run] each feature is read back and must report enabled"
        return 0
    fi

    local sa
    sa="$(gh_get "repos/$PUBLIC_REPO" '.security_and_analysis')"
    local ss sspp
    ss="$(jq -r '.secret_scanning.status // "disabled"' <<<"$sa")"
    sspp="$(jq -r '.secret_scanning_push_protection.status // "disabled"' <<<"$sa")"
    if [[ "$ss" != "enabled" || "$sspp" != "enabled" ]]; then
        # An enterprise policy can forbid modifying these two through the
        # API (HTTP 422) for every route: the combined PATCH and each
        # feature alone. When blocked, record an explicit owner-wait (the
        # policy is an enterprise-owner control, not a vendor API gap)
        # and continue: the gate cites private vulnerability reporting,
        # which is enabled and verified above, and the Dependabot
        # features below still apply.
        if ! gh_write PATCH "repos/$PUBLIC_REPO" \
            '{"security_and_analysis": {"secret_scanning": {"status": "enabled"}, "secret_scanning_push_protection": {"status": "enabled"}}}' 2>/dev/null; then
            if ! gh_write PATCH "repos/$PUBLIC_REPO" \
                '{"security_and_analysis": {"secret_scanning": {"status": "enabled"}}}' 2>/dev/null; then
                echo "[apply] OWNER-WAIT: enabling secret scanning was blocked by an enterprise policy (HTTP 422). The enterprise owner must enable secret scanning (and push protection) for $PUBLIC_REPO in the enterprise/repository security settings, or relax the policy that forbids repository admins from modifying security and analysis features. Recorded on the item's issue and on #360."
            fi
        fi
    else
        echo "[apply] SKIP: secret scanning and push protection already enabled"
    fi

    # Read-back through the dedicated endpoints, not the PATCH response:
    # the verification is what the gate cites. vulnerability-alerts answers
    # 204 (no body) when enabled and 404 when not, so the command's own
    # success is the verification — a body-based check would fail on the
    # enabled response.
    if gh_get "repos/$PUBLIC_REPO/vulnerability-alerts" '.' >/dev/null 2>&1; then
        echo "[apply] SKIP: Dependabot alerts already enabled"
    else
        gh_write PUT "repos/$PUBLIC_REPO/vulnerability-alerts"
    fi
    if ! gh_get "repos/$PUBLIC_REPO/vulnerability-alerts" '.' >/dev/null 2>&1; then
        die "Dependabot alerts did not verify enabled (GET returned an error)"
    fi

    local asf
    asf="$(gh_get "repos/$PUBLIC_REPO/automated-security-fixes" '.enabled' 2>/dev/null || echo "false")"
    if [[ "$asf" != "true" ]]; then
        gh_write PUT "repos/$PUBLIC_REPO/automated-security-fixes"
    else
        echo "[apply] SKIP: Dependabot security updates already enabled"
    fi
    asf="$(gh_get "repos/$PUBLIC_REPO/automated-security-fixes" '.enabled' 2>/dev/null || echo "false")"
    [[ "$asf" == "true" ]] || die "Dependabot security updates did not verify enabled (got: $asf)"

    sa="$(gh_get "repos/$PUBLIC_REPO" '.security_and_analysis')"
    ss="$(jq -r '.secret_scanning.status // "disabled"' <<<"$sa")"
    sspp="$(jq -r '.secret_scanning_push_protection.status // "disabled"' <<<"$sa")"
    if [[ "$ss" == "enabled" && "$sspp" == "enabled" ]]; then
        echo "[apply] verified: secret scanning and push protection enabled"
    else
        echo "[apply] OWNER-WAIT (verified): secret scanning=$ss push_protection=$sspp — blocked by the enterprise policy, not by this script; recorded on the item's issue and on #360 for the enterprise owner"
    fi
    echo "[apply] verified: Dependabot alerts and security updates enabled"
}

# ---------------------------------------------------------------------------
# Phase 6: rulesets, before the push
# ---------------------------------------------------------------------------

# sanitize_ruleset strips the server-assigned fields so a GET of the
# archive's ruleset can be POSTed to the new repo unchanged otherwise.
sanitize_ruleset() {
    jq 'del(.id, .node_id, ._links, .source, .source_type, .created_at, .updated_at, .current_user_can_bypass, .published_at)'
}

run_rulesets() {
    phase "rulesets: replicate live rulesets, then apply the committed one"
    log_action "GET /repos/$ARCHIVE_REPO/rulesets; POST each active branch ruleset that is missing on $PUBLIC_REPO"
    log_action "REPO=$PUBLIC_REPO bash scripts/apply-rulesets.sh (from inside the export)"
    if [[ "$APPLY" != true ]]; then
        return 0
    fi

    # Replicate: the archive holds the live truth, including the
    # Copilot-review ruleset that is not version-controlled.
    local replicated=0
    local ids
    ids="$(gh_get "repos/$ARCHIVE_REPO/rulesets?per_page=100" \
        '[.[] | select(.target == "branch" and .enforcement == "active") | .id] | .[]')"
    if [[ -n "$ids" ]]; then
        local existing_names
        existing_names="$(gh_get "repos/$PUBLIC_REPO/rulesets?per_page=100" '[.[].name]')"
        local id name body
        while IFS= read -r id; do
            [[ -n "$id" ]] || continue
            body="$(gh_get "repos/$ARCHIVE_REPO/rulesets/$id" '.')"
            name="$(jq -r '.name' <<<"$body")"
            if jq -e --arg n "$name" 'any(.[]; . == $n)' >/dev/null 2>&1 <<<"$existing_names"; then
                echo "[apply] SKIP: ruleset '$name' already exists on $PUBLIC_REPO"
                continue
            fi
            echo "[apply] replicating ruleset '$name' ($ARCHIVE_REPO -> $PUBLIC_REPO)"
            gh_write POST "repos/$PUBLIC_REPO/rulesets" "$(sanitize_ruleset <<<"$body")"
            replicated=$((replicated + 1))
        done <<<"$ids"
    fi
    echo "[apply] replicated $replicated ruleset(s)"

    # Apply the committed ruleset from inside the export, so what lands on
    # GitHub is exactly the ruleset file the public repo ships. The script
    # is idempotent and its stale-check audit fails on any leftover
    # required check that would block PRs forever.
    (cd "$EXPORT_DEST" && REPO="$PUBLIC_REPO" bash scripts/apply-rulesets.sh)
    echo "[apply] apply-rulesets.sh completed (committed main.json active, audit clean)"
}

# ---------------------------------------------------------------------------
# Phase 7: push only main
# ---------------------------------------------------------------------------

run_push() {
    phase "push: only the export's main (one fresh commit)"
    log_action "git -C $EXPORT_DEST push $PUBLIC_REPO_URL main:main (HTTPS, gh credential helper)"
    [[ "$APPLY" == true ]] || return 0
    # Private vulnerability reporting is the pre-push contract from #376.
    local pvr
    pvr="$(gh_get "repos/$PUBLIC_REPO/private-vulnerability-reporting" '.enabled' 2>/dev/null || echo "false")"
    [[ "$pvr" == "true" ]] || die "refusing to push: private vulnerability reporting is not verified enabled"
    git_https -C "$EXPORT_DEST" push "$PUBLIC_REPO_URL" main:main
    echo "[apply] pushed $SOURCE_HEAD to $PUBLIC_REPO main"
}

# ---------------------------------------------------------------------------
# Phase 8: wait for CI Success on the first commit
# ---------------------------------------------------------------------------

run_verify_ci() {
    phase "verify-ci: CI Success green on the public repo's first commit"
    if [[ "$WAIT_CI" == false ]]; then
        if [[ "$APPLY" == true ]]; then
            echo "[apply] --no-wait-ci: skipping the CI wait"
        else
            echo "[dry-run] would wait up to $CI_TIMEOUT_MIN minutes for CI Success on $SOURCE_HEAD"
        fi
        return 0
    fi
    if [[ "$APPLY" != true ]]; then
        echo "[dry-run] would poll GET /repos/$PUBLIC_REPO/commits/$SOURCE_HEAD/check-runs until the CI Success check completes (timeout ${CI_TIMEOUT_MIN}m)"
        return 0
    fi

    local timeout_seconds=$((CI_TIMEOUT_MIN * 60))
    local waited=0
    # A zero or negative poll interval would spin without ever advancing
    # the waited clock; one second is the floor.
    local poll="${CUTOVER_CI_POLL_SECONDS:-60}"
    if (( poll < 1 )); then
        poll=1
    fi
    while :
    do
        local run
        run="$(gh_get "repos/$PUBLIC_REPO/commits/$SOURCE_HEAD/check-runs?check_name=CI%20Success&per_page=100" \
            '[.check_runs[] | select(.name == "CI Success")][0] | if . == null then empty else (.status + " " + (.conclusion // "pending")) end' \
            2>/dev/null || echo "")"
        case "$run" in
            "completed success")
                echo "[apply] CI Success is green on $SOURCE_HEAD"
                return 0
                ;;
            completed*)
                die "CI Success concluded '$run' on $SOURCE_HEAD; see https://github.com/$PUBLIC_REPO/actions"
                ;;
        esac
        if (( waited >= timeout_seconds )); then
            die "CI Success did not complete within ${CI_TIMEOUT_MIN}m on $SOURCE_HEAD (last state: ${run:-none}); see https://github.com/$PUBLIC_REPO/actions"
        fi
        echo "[apply] waiting for CI Success on $SOURCE_HEAD (state: ${run:-not started}; waited ${waited}s)"
        sleep "$poll"
        waited=$((waited + poll))
    done
}

# ---------------------------------------------------------------------------
# Phase 9: create the cloud repo
# ---------------------------------------------------------------------------

run_create_cloud() {
    phase "create-cloud: private $CLOUD_REPO (transfer destination; C1 bootstraps it)"
    if [[ "$APPLY" != true ]]; then
        log_action "POST /orgs/$ORG/repos {name: lit-ledger-cloud, private: true, no auto_init}"
        return 0
    fi
    local presence
    presence="$(repo_name_if_real "$CLOUD_REPO")"
    if [[ "$presence" == "absent" ]]; then
        log_action "POST /orgs/$ORG/repos {name: lit-ledger-cloud, private: true, no auto_init}"
        [[ "$APPLY" == true ]] || return 0
        gh_write POST "orgs/$ORG/repos" "$(cat <<EOF
{
  "name": "lit-ledger-cloud",
  "description": $(jq -rn --arg d "$CLOUD_DESCRIPTION" '$d | tojson'),
  "private": true,
  "has_issues": true,
  "has_wiki": false,
  "has_projects": false,
  "auto_init": false
}
EOF
)"
    else
        log_skip "$CLOUD_REPO already exists"
    fi
    if [[ "$APPLY" == true ]]; then
        local priv
        priv="$(gh_get "repos/$CLOUD_REPO" '.private')"
        [[ "$priv" == "true" ]] || die "$CLOUD_REPO exists but is not private"
        echo "[apply] verified: $CLOUD_REPO is private"
    fi
}

# ---------------------------------------------------------------------------
# Phase 10: transfer the open issues
# ---------------------------------------------------------------------------

is_cloud_issue() {
    local number="$1" entry
    for entry in "${CLOUD_ISSUES[@]}"; do
        if [[ "$entry" == "$number" ]]; then
            return 0
        fi
    done
    return 1
}

run_transfer() {
    phase "transfer: every open issue moves (cloud set -> $CLOUD_REPO, rest -> $PUBLIC_REPO)"
    # The source is queried by its archive path: by this phase the rename
    # has happened (phase order), and the pre-rename path now resolves to
    # the new public repo.
    if [[ "$APPLY" != true ]]; then
        echo "[dry-run] open issues are enumerated at apply time; the C-track cloud set transfers to $CLOUD_REPO:"
        local entry
        for entry in "${CLOUD_ISSUES[@]}"; do
            echo "[dry-run]   #$entry -> $CLOUD_REPO"
        done
        echo "[dry-run] every other open issue -> $PUBLIC_REPO; the old→new map goes to $ISSUE_MAP_FILE"
        return 0
    fi

    # The snapshot of originally-open issues persists BEFORE the first
    # transfer: if a run dies partway, the rerun's live listing no longer
    # holds the issues the earlier run already moved, and rebuilding from
    # the live listing alone would never map them. A persisted snapshot
    # from a prior run wins; the live listing fills the gap on the first
    # run. Entries no longer open in the archive have already moved and
    # are skipped.
    local snapshot_file="$ISSUE_MAP_FILE.snapshot"
    local snapshot=""
    if [[ -f "$snapshot_file" ]] && jq -e '.schema == 1' "$snapshot_file" >/dev/null 2>&1; then
        echo "[apply] resuming from the persisted snapshot $snapshot_file"
        snapshot="$(jq -r '.issues[] | (.number | tostring) + "\t" + .title' "$snapshot_file")"
    else
        snapshot="$(list_open_issues "$ARCHIVE_REPO")"
        jq -n --arg source "$SOURCE_REPO" \
            '{schema: 1, source: $source, issues: []}' >"$snapshot_file"
        local number title
        while IFS=$'\t' read -r number title; do
            [[ -n "$number" ]] || continue
            jq --arg n "$number" --arg t "$title" \
                '.issues += [{number: ($n | tonumber), title: $t}]' "$snapshot_file" >"$snapshot_file.tmp"
            mv "$snapshot_file.tmp" "$snapshot_file"
        done <<<"$snapshot"
    fi
    if [[ -z "$snapshot" ]]; then
        echo "[apply] SKIP: no open issues remain in $ARCHIVE_REPO"
    fi

    local number title dest
    while IFS=$'\t' read -r number title; do
        [[ -n "$number" ]] || continue
        # An entry from a persisted snapshot may have moved in an earlier
        # run; only issues still open in the archive transfer now.
        local state
        state="$(gh_get "repos/$ARCHIVE_REPO/issues/$number" '.state' 2>/dev/null || echo "moved")"
        if [[ "$state" != "open" ]]; then
            echo "[apply] SKIP: #$number is no longer open in $ARCHIVE_REPO (already moved)"
            continue
        fi
        if is_cloud_issue "$number"; then
            dest="$CLOUD_REPO"
        else
            dest="$PUBLIC_REPO"
        fi
        echo "[apply] transferring #$number -> $dest ($title)"
        gh issue transfer "$number" "$dest" --repo "$ARCHIVE_REPO"
    done <<<"$snapshot"

    # Rebuild the map by exact title in the destinations: independent of
    # transfer output formatting, and idempotent on re-runs. Entries from
    # a prior run are preserved: a resume's snapshot only holds issues
    # still open in the archive, and overwriting the map would drop the
    # issues the earlier run already moved.
    local map_cloud="{}" map_public="{}"
    if [[ -f "$ISSUE_MAP_FILE" ]] && jq -e '.schema == 1' "$ISSUE_MAP_FILE" >/dev/null 2>&1; then
        map_cloud="$(jq -c '.cloud // {}' "$ISSUE_MAP_FILE")"
        map_public="$(jq -c '.public // {}' "$ISSUE_MAP_FILE")"
        echo "[apply] merging with existing map entries from $ISSUE_MAP_FILE"
    fi
    while IFS=$'\t' read -r number title; do
        [[ -n "$number" ]] || continue
        dest="$PUBLIC_REPO"
        if is_cloud_issue "$number"; then
            dest="$CLOUD_REPO"
        fi
        local new_number
        new_number="$(title_to_number "$dest" "$title")"
        if [[ -z "$new_number" ]]; then
            die "cannot resolve #$number ($title) in $dest after transfer; the map is incomplete"
        fi
        echo "[apply] map: #$number -> $dest#$new_number"
        if [[ "$dest" == "$CLOUD_REPO" ]]; then
            map_cloud="$(jq -c --arg o "$number" --arg n "$new_number" '. + {($o): $n}' <<<"$map_cloud")"
        else
            map_public="$(jq -c --arg o "$number" --arg n "$new_number" '. + {($o): $n}' <<<"$map_public")"
        fi
    done <<<"$snapshot"

    jq -n \
        --arg source "$SOURCE_REPO" \
        --arg cloud "$CLOUD_REPO" \
        --arg public "$PUBLIC_REPO" \
        --argjson cloudMap "$map_cloud" \
        --argjson publicMap "$map_public" \
        '{schema: 1, source: $source, destinations: {cloud: $cloud, public: $public}, cloud: $cloudMap, public: $publicMap}' \
        >"$ISSUE_MAP_FILE"
    echo "[apply] issue map written to $ISSUE_MAP_FILE"
    # The transfer window is closed: every snapshot entry is mapped, so
    # the persisted snapshot has served its purpose.
    rm -f "$snapshot_file"
}

# ---------------------------------------------------------------------------
# Phase 11: archive the old repo
# ---------------------------------------------------------------------------

run_archive() {
    phase "archive: $ARCHIVE_REPO becomes read-only"
    if [[ "$APPLY" == true ]]; then
        local archived
        archived="$(repo_field "$ARCHIVE_REPO" '.archived')"
        if [[ "$archived" == "true" ]]; then
            echo "[apply] SKIP: $ARCHIVE_REPO is already archived"
            return 0
        fi
        if [[ "$archived" == "absent" ]]; then
            die "cannot find $ARCHIVE_REPO to archive"
        fi
        gh_write PATCH "repos/$ARCHIVE_REPO" \
            "{\"archived\": true, \"description\": $(jq -rn --arg d "$ARCHIVE_DESCRIPTION" '$d | tojson')}"
        archived="$(repo_field "$ARCHIVE_REPO" '.archived')"
        [[ "$archived" == "true" ]] || die "archiving did not take effect (archived: $archived)"
        echo "[apply] verified: $ARCHIVE_REPO is archived (read-only)"
    else
        log_action "PATCH /repos/$ARCHIVE_REPO {archived: true, description: archive pointer}"
    fi
}

# ---------------------------------------------------------------------------
# Phase 12: local checkout alignment
# ---------------------------------------------------------------------------

run_local() {
    phase "local: repoint origin at $PUBLIC_REPO_URL"
    log_action "git remote set-url origin $PUBLIC_REPO_URL"
    log_action "git fetch origin main"
    [[ "$APPLY" == true ]] || return 0
    git remote set-url origin "$PUBLIC_REPO_URL"
    git_https fetch origin main
    echo "[apply] origin now resolves to $PUBLIC_REPO (fetched main: $(git rev-parse FETCH_HEAD))"
    if [[ "$RESET_LOCAL_MAIN" == true ]]; then
        echo "[apply] resetting local main to the new public main (local-only commits are discarded)"
        git checkout main
        git reset --hard FETCH_HEAD
        git status -sb | head -n 1
    else
        echo "[apply] local main untouched; align it manually when ready:"
        echo "[apply]   git switch main && git reset --hard \$(git rev-parse FETCH_HEAD)"
    fi
}

# ---------------------------------------------------------------------------
# Args and main
# ---------------------------------------------------------------------------

parse_args() {
    while (($# > 0)); do
        case "$1" in
            --apply)
                APPLY=true
                shift
                ;;
            --export-dest)
                [[ $# -ge 2 ]] || die "--export-dest needs a directory"
                EXPORT_DEST="$2"
                shift 2
                ;;
            --skip-gates)
                RUN_GATES=false
                shift
                ;;
            --issue-map)
                [[ $# -ge 2 ]] || die "--issue-map needs a file path"
                ISSUE_MAP_FILE="$2"
                shift 2
                ;;
            --no-wait-ci)
                WAIT_CI=false
                shift
                ;;
            --ci-timeout-min)
                [[ $# -ge 2 ]] || die "--ci-timeout-min needs a number"
                CI_TIMEOUT_MIN="$2"
                shift 2
                ;;
            --reset-local-main)
                RESET_LOCAL_MAIN=true
                shift
                ;;
            --help | -h)
                usage
                exit 0
                ;;
            *)
                die "unknown argument: $1 (see --help)"
                ;;
        esac
    done
}

main() {
    parse_args "$@"

    echo "publish-public-repo.sh — O7 cutover ($SOURCE_REPO -> public $PUBLIC_REPO, ADR 0011)"
    if [[ "$APPLY" != true ]]; then
        echo "DRY RUN — no network calls, nothing changes; pass --apply to execute."
    fi
    echo "export destination: $EXPORT_DEST (gates: $([[ "$RUN_GATES" == true ]] && echo on || echo off))"
    echo "issue map: $ISSUE_MAP_FILE"

    run_preflight
    run_export
    run_rename
    run_create_public
    run_pvr
    run_security
    run_rulesets
    run_push
    run_verify_ci
    run_create_cloud
    run_transfer
    run_archive
    run_local

    echo ""
    if [[ "$APPLY" == true ]]; then
        echo "Cutover complete. Public repo: $PUBLIC_REPO_URL (first commit: $SOURCE_HEAD)"
        echo "Issue map: $ISSUE_MAP_FILE"
    else
        echo "Dry run complete. Review the plan above, then run with --apply."
    fi
}

main "$@"
