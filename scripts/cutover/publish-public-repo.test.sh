#!/usr/bin/env bash
# scripts/cutover/publish-public-repo.test.sh
# Behavioral tests for the O7 cutover script. PATH-stubs a fake `gh` and a
# fake `git`, and the temp repo gets a fake scripts/export-public-tree.sh,
# so the tests never touch the network and never mutate the real checkout.
#
# The fake `gh` is a small stateful GitHub: reads serve fixture files from
# <bin>/state/<VERB>_<flattened-path>, falling back to ANY_<flattened-path>;
# a missing file acts as GitHub's 404, and `issues?` listings fall back to
# an empty page like GitHub's out-of-range pages. Mutations update that
# state the way GitHub would — org-repo POSTs create the repo's state
# file, the rename PATCH moves the state file and rewrites its identity,
# the archive PATCH sets archived, a security PATCH merges its block, and
# the security-feature PUTs write enabled read-backs — so a whole cutover
# runs against coherent state and the per-phase skip logic is exercised
# for real. Every mutating call is recorded to <bin>/calls for order and
# count assertions. Mirrors the *.test.sh pattern used by
# scripts/apply-rulesets.test.sh (PASS/FAIL counters, `report` helper,
# mktemp -d stub dirs, restore PATH, exit 1 on any failure). The real jq
# is used.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/publish-public-repo.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

assert_contains() {
  local haystack="$1" needle="$2" name="$3"
  if grep -qF -- "$needle" <<<"$haystack"; then
    report "$name" pass
  else
    report "$name (missing: $needle)" fail
  fi
}

assert_not_contains() {
  local haystack="$1" needle="$2" name="$3"
  if grep -qF -- "$needle" <<<"$haystack"; then
    report "$name (unexpected: $needle)" fail
  else
    report "$name" pass
  fi
}

# first_call_line <calls-file> <ERE>: 1-based line of the first recorded
# call matching the expression, or empty.
first_call_line() {
  grep -nE -- "$2" "$1" 2>/dev/null | head -n 1 | cut -d: -f1 || true
}

assert_call_order() {
  local calls="$1" first="$2" second="$3" name="$4"
  local a b
  a="$(first_call_line "$calls" "$first")"
  b="$(first_call_line "$calls" "$second")"
  if [[ -n "$a" && -n "$b" && "$a" -lt "$b" ]]; then
    report "$name" pass
  else
    report "$name ('$first' line ${a:-none} !< '$second' line ${b:-none})" fail
  fi
}

# assert_call_count <calls> <ERE> <want> <name>
assert_call_count() {
  local calls="$1" pattern="$2" want="$3" name="$4"
  local got
  got="$(grep -cE -- "$pattern" "$calls" 2>/dev/null || true)"
  if [[ "$got" == "$want" ]]; then
    report "$name" pass
  else
    report "$name (expected $want of '$pattern', got $got)" fail
  fi
}

# ---------------------------------------------------------------------------
# Stub binaries
# ---------------------------------------------------------------------------

write_stub_gh() {
  local bin="$1"
  mkdir -p "$bin/state"
  cat >"$bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
self_dir="$(cd "$(dirname "$(command -v gh)")" && pwd -P)"
calls="$self_dir/calls"
state="$self_dir/state"

flat() { printf '%s' "$1" | tr '/?&= %' '_______'; }

verb="GET"
path=""
jq_filter=""
body=""
prev=""
skip_next=0
saw_input=0
args=("$@")
for arg in "${args[@]}"; do
  case "$prev" in
    --method) verb="$arg" ;;
    --input) saw_input=1 ;;
    --jq|-q) jq_filter="$arg" ;;
  esac
  case "$arg" in
    --method|--input|--jq|-q) skip_next=1 ;;
    -*) : ;;
    *) if [[ "$skip_next" != 1 ]]; then path="$arg"; fi; skip_next=0 ;;
  esac
  prev="$arg"
done
# gh api reads stdin only when --input is passed; the fake mirrors that so
# a body-less mutation can never hang on an inherited stdin.
if [[ "$saw_input" == 1 ]]; then
  body="$(cat)"
fi

if [[ "${1:-}" == "issue" && "${2:-}" == "transfer" ]]; then
  printf 'ISSUE-TRANSFER %s -> %s\n' "$3" "$4" >>"$calls"
  exit 0
fi

if [[ "${1:-}" != "api" ]]; then
  echo "stub gh: unsupported subcommand: $*" >&2
  exit 64
fi

if [[ "$path" == "user" ]]; then
  printf 'GET user\n' >>"$calls"
  cat "$self_dir/user_login" 2>/dev/null || echo "agent-actor"
  exit 0
fi

# --- mutations that change served state, the way GitHub would --------------

if [[ "$verb" != "GET" && "$path" == orgs/*/repos ]]; then
  printf '%s %s\n' "$verb" "$path" >>"$calls"
  org="${path#orgs/}"
  org="${org%/repos}"
  name="$(jq -r '.name' - <<<"$body")"
  jq '{full_name: ("'"$org"'/" + .name), name: .name, description: .description, homepage: .homepage, private: (.private == true), visibility: (if ((.private // false) == true) then "private" else "public" end), archived: false, allow_squash_merge: (if has("allow_squash_merge") then .allow_squash_merge else true end), allow_merge_commit: (if has("allow_merge_commit") then .allow_merge_commit else true end), allow_rebase_merge: (if has("allow_rebase_merge") then .allow_rebase_merge else true end), permissions: {admin: true}}' \
    - <<<"$body" >"$state/ANY_repos_${org}_${name}"
  exit 0
fi

# The security-feature PUTs are handled before the generic repos/*
# mutation branch: they write the enabled read-backs the script verifies.
if [[ "$verb" == "PUT" ]]; then
  case "$path" in
    repos/*/private-vulnerability-reporting)
      printf '%s %s\n' "$verb" "$path" >>"$calls"
      printf '{"enabled": true}\n' >"$state/ANY_$(flat "$path")"
      exit 0
      ;;
    repos/*/vulnerability-alerts)
      # GitHub answers GET with 204 and NO body when enabled; the empty
      # state file stands in for that, and the script verifies through the
      # command's success, not through a body field.
      printf '%s %s\n' "$verb" "$path" >>"$calls"
      : >"$state/ANY_$(flat "$path")"
      exit 0
      ;;
    repos/*/automated-security-fixes)
      printf '%s %s\n' "$verb" "$path" >>"$calls"
      printf '{"enabled": true, "paused": false}\n' >"$state/ANY_$(flat "$path")"
      exit 0
      ;;
  esac
fi

if [[ "$verb" != "GET" && "$path" == repos/* ]]; then
  flat_path="$(flat "$path")"
  target=""
  for candidate in "$state/ANY_$flat_path" "$state/GET_$flat_path"; do
    if [[ -f "$candidate" ]]; then
      target="$candidate"
      break
    fi
  done
  printf '%s %s\n' "$verb" "$path" >>"$calls"

  new_name="$(jq -r '.name // empty' - <<<"$body" 2>/dev/null || true)"
  if [[ -n "$new_name" && -n "$target" ]]; then
    # Rename: move the state file and rewrite the served identity.
    new_flat="$(flat "${path%/*}/$new_name")"
    mv "$target" "$state/ANY_$new_flat"
    target="$state/ANY_$new_flat"
    jq --arg n "$new_name" '.name = $n | .full_name = ((.full_name | split("/")[0]) + "/" + $n)' \
      "$target" >"$target.tmp"
    mv "$target.tmp" "$target"
    exit 0
  fi

  if [[ "$(jq -r 'if has("archived") then "yes" else "no" end' - <<<"$body" 2>/dev/null || echo no)" == "yes" && -n "$target" ]]; then
    jq --argjson a "$(jq '.archived' - <<<"$body")" '.archived = $a' "$target" >"$target.tmp"
    mv "$target.tmp" "$target"
    exit 0
  fi

  if [[ "$(jq -r 'if has("security_and_analysis") then "yes" else "no" end' - <<<"$body" 2>/dev/null || echo no)" == "yes" && -n "$target" ]]; then
    jq --argjson patch "$body" \
      '.security_and_analysis = ((.security_and_analysis // {}) * $patch.security_and_analysis)' \
      "$target" >"$target.tmp"
    mv "$target.tmp" "$target"
    exit 0
  fi
  # topics PUTs and ruleset POSTs land here: recorded, no state change.
  exit 0
fi

# --- reads ------------------------------------------------------------------

printf '%s %s\n' "$verb" "$path" >>"$calls"
flat_path="$(flat "$path")"

if [[ "$path" == *"issues?"* ]]; then
  if [[ -f "$state/GET_$flat_path" ]]; then
    if [[ -n "$jq_filter" ]]; then
      jq -r "$jq_filter" "$state/GET_$flat_path"
    else
      cat "$state/GET_$flat_path"
    fi
  else
    if [[ -n "$jq_filter" ]]; then
      jq -r "$jq_filter" - <<<"[]"
    else
      echo "[]"
    fi
  fi
  exit 0
fi

for candidate in "$state/${verb}_$flat_path" "$state/ANY_$flat_path"; do
  if [[ -f "$candidate" ]]; then
    # An empty state file stands in for GitHub's bodyless 204; gh prints
    # nothing and succeeds. gh api --jq filters the response (raw output
    # for strings); the fake honors the filter through the real jq like
    # the server would.
    if [[ -s "$candidate" && -n "$jq_filter" ]]; then
      jq -r "$jq_filter" "$candidate"
    elif [[ -s "$candidate" ]]; then
      cat "$candidate"
    fi
    exit 0
  fi
done
exit 1
EOF
  chmod +x "$bin/gh"
}

# write_stub_npm <bin-dir>: the toolchain preflight reads npm --version and
# compares it against the packageManager pin (npm@1.2.3 in the temp repo's
# package.json), so the stub reports exactly that. It refuses everything
# else; the --skip-gates fallback never reaches it because the fake export
# script creates node_modules.
write_stub_npm() {
  local bin="$1"
  cat >"$bin/npm" <<'EOF'
#!/usr/bin/env bash
if [[ "${1:-}" == "--version" ]]; then
  echo "1.2.3"
  exit 0
fi
echo "stub npm: unsupported subcommand: $*" >&2
exit 64
EOF
  chmod +x "$bin/npm"
}

# write_stub_git <bin-dir>: the fake `git`. rev-parse --abbrev-ref prints
# branch (default main); rev-parse HEAD / FETCH_HEAD print head /
# fetch_head (default the fixed sha, so the preflight equality passes
# unless a test diverges fetch_head). fetch/push/remote/checkout/reset/
# status/switch record and succeed; git_fail_<cmd> makes <cmd> exit 1.
write_stub_git() {
  local bin="$1"
  cat >"$bin/git" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
self_dir="$(cd "$(dirname "$(command -v git)")" && pwd -P)"
calls="$self_dir/calls"

# Strip global git options (-c <k=v>, -C <dir>, bare flags) so the record
# line and the subcommand see the plain git words.
args=("$@")
cleaned=()
i=0
while (( i < ${#args[@]} )); do
  a="${args[i]}"
  case "$a" in
    # -c/-C consume a value; every other word (flags included) stays, so
    # rev-parse's --abbrev-ref survives into the cleaned list.
    -c | -C) i=$((i + 2)) ;;
    *) cleaned+=("$a"); i=$((i + 1)) ;;
  esac
done
printf 'git %s\n' "${cleaned[*]:-}" >>"$calls"

cmd="${cleaned[0]:-}"
if [[ "$cmd" == "rev-parse" ]]; then
  if [[ " ${cleaned[*]} " == *" --abbrev-ref "* ]]; then
    cat "$self_dir/branch" 2>/dev/null || echo "main"
    exit 0
  fi
  what="${cleaned[${#cleaned[@]} - 1]}"
  case "$what" in
    HEAD) cat "$self_dir/head" 2>/dev/null || echo "0123456789abcdef0123456789abcdef01234567" ;;
    FETCH_HEAD) cat "$self_dir/fetch_head" 2>/dev/null || echo "0123456789abcdef0123456789abcdef01234567" ;;
    *)
      echo "stub git: unsupported rev-parse target: $what" >&2
      exit 64
      ;;
  esac
  exit 0
fi

if [[ -f "$self_dir/git_fail_$cmd" ]]; then
  echo "stub git: $cmd failed (state file present)" >&2
  exit 1
fi

case "$cmd" in
  fetch | push | remote | checkout | reset | status | switch) exit 0 ;;
  *)
    echo "stub git: unsupported subcommand: ${cleaned[*]:-}" >&2
    exit 64
    ;;
esac
EOF
  chmod +x "$bin/git"
}

# write_fake_export_script <repo>: stands in for the real O6a builder. It
# records its invocation (a FAKE-EXPORT marker into the shared calls log
# via CUTOVER_TEST_CALLS, plus a local export_calls file), then produces
# the export directory with the three things later phases touch: the
# provenance marker, a scripts/apply-rulesets.sh that logs its REPO env,
# and a node_modules directory.
write_fake_export_script() {
  local repo="$1"
  cat >"$repo/scripts/export-public-tree.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
self_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
dest=""
gates=false
for arg in "$@"; do
  case "$arg" in
    --gates) gates=true ;;
    -*) : ;;
    *) dest="$arg" ;;
  esac
done
printf '%s\n' "$*" >>"$self_dir/export_calls"
if [[ -n "${CUTOVER_TEST_CALLS:-}" ]]; then
  printf 'FAKE-EXPORT %s\n' "$*" >>"$CUTOVER_TEST_CALLS"
fi
mkdir -p "$dest/scripts" "$dest/node_modules/yaml"
printf '{"schema": 1}\n' >"$dest/.public-export.json"
cat >"$dest/scripts/apply-rulesets.sh" <<'INNER'
#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
printf 'APPLY-RULESETS REPO=%s\n' "${REPO:-unset}" >>"$here/apply_rulesets_calls"
INNER
chmod +x "$dest/scripts/apply-rulesets.sh"
if [[ "$gates" == true ]]; then
  echo "fake export gates ran"
fi
EOF
  chmod +x "$repo/scripts/export-public-tree.sh"
}

# run_cutover <case-dir> [args...]: run the target inside a temp repo with
# the stub PATH and CUTOVER_CI_POLL_SECONDS=0. Fixture state files written
# under <case-dir>/bin/state survive across invocations; the calls log and
# the identity files reset each run. Prints stdout+stderr; leaves the exit
# code in <case-dir>/exit.
run_cutover() {
  local case_dir="$1"
  shift
  local repo="$case_dir/repo"
  rm -f "$case_dir/out" "$case_dir/exit" "$case_dir/bin/calls"
  mkdir -p "$repo/scripts/cutover" "$case_dir/bin/state"
  cp "$TARGET" "$repo/scripts/cutover/"
  printf '{"packageManager": "npm@1.2.3"}\n' >"$repo/package.json"
  printf 'go 1.99\n' >"$repo/go.mod"
  write_stub_gh "$case_dir/bin"
  write_stub_git "$case_dir/bin"
  write_stub_npm "$case_dir/bin"
  write_fake_export_script "$repo"
  # CUTOVER_TEST_KEEP_IDENTITY=1 leaves head/fetch_head/branch as a prior
  # step wrote them (the diverged-HEAD case); default identity files make
  # the preflight HEAD == origin/main check pass.
  if [[ "${CUTOVER_TEST_KEEP_IDENTITY:-0}" != "1" ]]; then
    echo "agent-actor" >"$case_dir/bin/user_login"
    echo "0123456789abcdef0123456789abcdef01234567" >"$case_dir/bin/head"
    echo "0123456789abcdef0123456789abcdef01234567" >"$case_dir/bin/fetch_head"
  fi
  local rc=0
  (
    cd "$repo"
    export PATH="$case_dir/bin:$PATH"
    export CUTOVER_CI_POLL_SECONDS=0
    export CUTOVER_TEST_CALLS="$case_dir/bin/calls"
    # The apply path requires a token to be present; tests default to a
    # dummy value, and CUTOVER_TEST_NO_TOKEN=1 removes it for the
    # fail-closed case.
    if [[ "${CUTOVER_TEST_NO_TOKEN:-0}" == "1" ]]; then
      unset GH_TOKEN
    else
      export GH_TOKEN="stub-token"
    fi
    bash scripts/cutover/publish-public-repo.sh "$@"
  ) >"$case_dir/out" 2>&1 || rc=$?
  echo "$rc" >"$case_dir/exit"
  cat "$case_dir/out"
}

# fixture <case-dir> <name>: write a fixture file under the state dir.
fixture() {
  local case_dir="$1" name="$2"
  mkdir -p "$case_dir/bin/state"
  cat >"$case_dir/bin/state/$name"
}

FIXED_SHA="0123456789abcdef0123456789abcdef01234567"

# fresh_source_fixtures <case-dir>: state for a cutover starting from the
# untouched repo (source = lit-ledger, nothing else exists yet).
fresh_source_fixtures() {
  local case_dir="$1"
  fixture "$case_dir" "ANY_repos_Ambiguous-Interactive_lit-ledger" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger", "name": "lit-ledger", "visibility": "private", "private": true, "archived": false, "permissions": {"admin": true}}
EOF
  # live rulesets on the archive: the Copilot review ruleset (not
  # version-controlled) is what the replication phase must carry over.
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_per_page_100" <<'EOF'
[{"id": 101, "target": "branch", "enforcement": "active", "name": "Copilot review"}]
EOF
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_101" <<'EOF'
{"name": "Copilot review", "target": "branch", "enforcement": "active", "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"]}}, "rules": [{"type": "deletion"}]}
EOF
  # the future public repo has no rulesets before replication.
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger_rulesets_per_page_100" <<'EOF'
[]
EOF
  # open issues of the source, queried by its archive path: one
  # cloud-track, one public-track, and one PR that must be filtered out.
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 377, "title": "C1: create lit-ledger-cloud"}, {"number": 400, "title": "Report release version"}, {"number": 444, "title": "A pull request", "pull_request": {"url": "x"}}]
EOF
  # the per-issue state reads the transfer loop makes before moving an
  # issue (both are still open in the archive).
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_377" <<'EOF'
{"state": "open"}
EOF
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_400" <<'EOF'
{"state": "open"}
EOF
  # destination listings the title matcher resolves against.
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger-cloud_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 1, "title": "C1: create lit-ledger-cloud"}]
EOF
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 2, "title": "Report release version"}]
EOF
  # CI Success on the pushed (fixed) commit.
  fixture "$case_dir" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_${FIXED_SHA}_check-runs_check_name_CI_20Success_per_page_100" <<'EOF'
{"check_runs": [{"name": "CI Success", "status": "completed", "conclusion": "success"}]}
EOF
}

# ---------------------------------------------------------------------------
# Cases
# ---------------------------------------------------------------------------

case_dir="$(mktemp -d)"
trap 'rm -rf "$case_dir"' EXIT

# --- dry-run: the full plan with no network calls --------------------------

run_cutover "$case_dir/dry"
out="$(cat "$case_dir/dry/out")"
report "dry-run exits 0" "$([[ "$(cat "$case_dir/dry/exit")" == "0" ]] && echo pass || echo fail)"
assert_not_contains "$out" "[apply]" "dry-run prints no [apply] lines"
assert_contains "$out" "DRY RUN" "dry-run banner present"
for phase_plan in \
  "PATCH /repos/Ambiguous-Interactive/lit-ledger {name: lit-ledger-archive" \
  "POST /orgs/Ambiguous-Interactive/repos {name: lit-ledger, private: false" \
  "private-vulnerability-reporting" \
  "secret_scanning_push_protection" \
  "vulnerability-alerts" \
  "automated-security-fixes" \
  "apply-rulesets.sh" \
  "push https://github.com/Ambiguous-Interactive/lit-ledger.git main:main" \
  "{name: lit-ledger-cloud, private: true" \
  "archived: true" \
  "git remote set-url origin"; do
  assert_contains "$out" "$phase_plan" "dry-run plan names: $phase_plan"
done
assert_call_count "$case_dir/dry/bin/calls" "^(GET|PATCH|POST|PUT|DELETE|ISSUE-TRANSFER)" "0" "dry-run makes no GitHub calls at all"

# --- apply without GH_TOKEN fails closed -----------------------------------

CUTOVER_TEST_NO_TOKEN=1 run_cutover "$case_dir/notoken" --apply
report "apply without GH_TOKEN exits nonzero" "$([[ "$(cat "$case_dir/notoken/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$(cat "$case_dir/notoken/out")" "GH_TOKEN is empty" "missing token is the reported reason"
assert_call_count "$case_dir/notoken/bin/calls" "^(PATCH|POST|PUT|DELETE|ISSUE-TRANSFER)" "0" "no mutations happen without a token"

# --- apply: the happy path --------------------------------------------------

fresh_source_fixtures "$case_dir/apply"
run_cutover "$case_dir/apply" --apply --issue-map "$case_dir/map.json"
out="$(cat "$case_dir/apply/out")"
report "apply exits 0" "$([[ "$(cat "$case_dir/apply/exit")" == "0" ]] && echo pass || echo fail)"
assert_contains "$out" "Cutover complete" "apply completes"
assert_contains "$out" "verified: {\"enabled\":true}" "PVR verifies enabled"
assert_contains "$out" "CI Success is green" "CI Success verifies green"
assert_contains "$out" "issue map written" "issue map written"

calls="$case_dir/apply/bin/calls"
# The rename PATCH and the secret-scanning PATCH hit the same path string
# (repos/lit-ledger names both the old source and the new public repo), so
# the two together are the expected count for that line.
assert_call_count "$calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger$" "2" "rename + security PATCHes happen once each"
assert_call_count "$calls" "^POST orgs/Ambiguous-Interactive/repos" "2" "public + cloud repos created"
assert_call_count "$calls" "^PUT repos/Ambiguous-Interactive/lit-ledger/topics" "1" "topics set"
assert_call_count "$calls" "^PUT repos/Ambiguous-Interactive/lit-ledger/private-vulnerability-reporting" "1" "PVR enabled"
assert_call_count "$calls" "^PUT repos/Ambiguous-Interactive/lit-ledger/vulnerability-alerts" "1" "Dependabot alerts enabled"
assert_call_count "$calls" "^PUT repos/Ambiguous-Interactive/lit-ledger/automated-security-fixes" "1" "Dependabot security updates enabled"
assert_call_count "$calls" "^POST repos/Ambiguous-Interactive/lit-ledger/rulesets" "1" "Copilot ruleset replicated"
assert_call_count "$calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger-archive$" "1" "archive PATCH happens once"
assert_call_count "$calls" "^ISSUE-TRANSFER" "2" "two issues transferred (PR filtered)"
assert_call_count "$calls" "^git push" "1" "one push"
assert_call_count "$calls" "^git remote set-url" "1" "origin repointed"
assert_not_contains "$calls" "ISSUE-TRANSFER 444" "PRs are not transferred"

assert_call_order "$calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger$" "^POST orgs/Ambiguous-Interactive/repos" "rename before create"
assert_call_order "$calls" "private-vulnerability-reporting" "^git push" "PVR before push"
assert_call_order "$calls" "^POST repos/Ambiguous-Interactive/lit-ledger/rulesets" "^git push" "rulesets before push"
assert_call_order "$calls" "^ISSUE-TRANSFER" "^PATCH repos/Ambiguous-Interactive/lit-ledger-archive$" "transfers before archive"
assert_call_order "$calls" "^git push" "check-runs" "push before CI wait"
assert_call_order "$calls" "FAKE-EXPORT" "^PATCH repos/Ambiguous-Interactive/lit-ledger$" "export builds before the rename"

assert_contains "$(grep '^ISSUE-TRANSFER' "$calls")" "ISSUE-TRANSFER 377 -> Ambiguous-Interactive/lit-ledger-cloud" "cloud issue routes to the cloud repo"
assert_contains "$(grep '^ISSUE-TRANSFER' "$calls")" "ISSUE-TRANSFER 400 -> Ambiguous-Interactive/lit-ledger" "public issue routes to the public repo"

assert_contains "$(cat "$case_dir/apply/repo/scripts/export_calls")" "--gates" "export runs its gate suite by default"
assert_contains "$(cat "$case_dir/apply/lit-ledger-public-export/apply_rulesets_calls" 2>/dev/null || echo missing)" \
  "APPLY-RULESETS REPO=Ambiguous-Interactive/lit-ledger" "apply-rulesets runs in the export targeting the public repo"

# the map file pairs old and new numbers per destination.
map_ok=false
if [[ -f "$case_dir/map.json" ]] \
  && jq -e '.schema == 1' "$case_dir/map.json" >/dev/null \
  && jq -e '.cloud["377"] == "1"' "$case_dir/map.json" >/dev/null \
  && jq -e '.public["400"] != null' "$case_dir/map.json" >/dev/null \
  && jq -e '.cloud["400"] == null' "$case_dir/map.json" >/dev/null \
  && jq -e '.public["377"] == null' "$case_dir/map.json" >/dev/null; then
  map_ok=true
fi
report "issue map pairs old and new numbers per destination" "$([[ "$map_ok" == true ]] && echo pass || echo fail)"

# --- the stub's served state reflects what GitHub would hold ----------------

archive_state="$case_dir/apply/bin/state/ANY_repos_Ambiguous-Interactive_lit-ledger-archive"
if [[ -f "$archive_state" ]] && jq -e '.archived == true and .full_name == "Ambiguous-Interactive/lit-ledger-archive"' "$archive_state" >/dev/null; then
  report "archive state: renamed, then archived read-only" pass
else
  report "archive state: renamed, then archived read-only" fail
fi
public_state="$case_dir/apply/bin/state/ANY_repos_Ambiguous-Interactive_lit-ledger"
if [[ -f "$public_state" ]] \
  && jq -e '.visibility == "public" and .homepage == "https://litledger.io"' "$public_state" >/dev/null \
  && jq -e '.security_and_analysis.secret_scanning.status == "enabled"' "$public_state" >/dev/null; then
  report "public repo state: public, homepage set, secret scanning enabled" pass
else
  report "public repo state: public, homepage set, secret scanning enabled" fail
fi

# --- fail closed: PVR must verify before any push ---------------------------

fresh_source_fixtures "$case_dir/nopvr"
# A poisoned read-back that outranks the PUT's state write: the run must
# refuse to push when the verification says disabled.
fixture "$case_dir/nopvr" "GET_repos_Ambiguous-Interactive_lit-ledger_private-vulnerability-reporting" <<'EOF'
{"enabled": false}
EOF
run_cutover "$case_dir/nopvr" --apply
out="$(cat "$case_dir/nopvr/out")"
report "unverified PVR fails the run" "$([[ "$(cat "$case_dir/nopvr/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$out" "did not verify enabled" "the PVR failure is the reported reason"
assert_call_count "$case_dir/nopvr/bin/calls" "^git push" "0" "no push happens without verified PVR"

# --- fail closed: CI Success must conclude success --------------------------

fresh_source_fixtures "$case_dir/redci"
fixture "$case_dir/redci" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_${FIXED_SHA}_check-runs_check_name_CI_20Success_per_page_100" <<'EOF'
{"check_runs": [{"name": "CI Success", "status": "completed", "conclusion": "failure"}]}
EOF
run_cutover "$case_dir/redci" --apply
out="$(cat "$case_dir/redci/out")"
report "red CI Success fails the run" "$([[ "$(cat "$case_dir/redci/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$out" "concluded" "the CI failure is reported"
assert_call_count "$case_dir/redci/bin/calls" "^POST orgs/Ambiguous-Interactive/repos" "1" "the failure lands after the create, before the cloud repo"

# --- fail closed: diverged main refuses to export ---------------------------

fresh_source_fixtures "$case_dir/diverged"
run_cutover "$case_dir/diverged" --apply
printf '%s\n' "fedcba9876543210fedcba9876543210fedcba98" >"$case_dir/diverged/bin/fetch_head"
CUTOVER_TEST_KEEP_IDENTITY=1 run_cutover "$case_dir/diverged" --apply
out="$(cat "$case_dir/diverged/out")"
report "diverged main fails the run" "$([[ "$(cat "$case_dir/diverged/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$out" "origin/main" "the divergence is the reported reason"
assert_call_count "$case_dir/diverged/bin/calls" "^(PATCH|POST|PUT|ISSUE-TRANSFER)" "0" "nothing mutates on a stale HEAD"
if [[ "$(wc -l <"$case_dir/diverged/repo/scripts/export_calls")" == "1" ]]; then
  report "stale HEAD exports nothing new" pass
else
  report "stale HEAD exports nothing new" fail
fi

# --- fail closed: a non-admin token refuses to run --------------------------

fresh_source_fixtures "$case_dir/noadmin"
fixture "$case_dir/noadmin" "ANY_repos_Ambiguous-Interactive_lit-ledger" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger", "name": "lit-ledger", "visibility": "private", "private": true, "archived": false, "permissions": {"admin": false}}
EOF
run_cutover "$case_dir/noadmin" --apply
out="$(cat "$case_dir/noadmin/out")"
report "non-admin token fails the run" "$([[ "$(cat "$case_dir/noadmin/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$out" "lacks admin" "the admin failure is the reported reason"
assert_call_count "$case_dir/noadmin/bin/calls" "^(PATCH|POST|PUT|ISSUE-TRANSFER)" "0" "nothing mutates without admin"

# --- idempotent re-run against the finished state ---------------------------

# Finished cutover: public live and configured, archive read-only, no open
# issues. The completion short-circuit must exit 0 without any mutation.
run_cutover "$case_dir/done" --apply
fixture "$case_dir/done" "ANY_repos_Ambiguous-Interactive_lit-ledger" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger", "name": "lit-ledger", "visibility": "public", "private": false, "archived": false, "homepage": "https://litledger.io", "permissions": {"admin": true}, "security_and_analysis": {"secret_scanning": {"status": "enabled"}, "secret_scanning_push_protection": {"status": "enabled"}}}
EOF
fixture "$case_dir/done" "ANY_repos_Ambiguous-Interactive_lit-ledger-archive" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger-archive", "name": "lit-ledger-archive", "visibility": "private", "private": true, "archived": true, "permissions": {"admin": true}}
EOF
fixture "$case_dir/done" "GET_repos_Ambiguous-Interactive_lit-ledger_issues_state_open_per_page_100_page_1" <<'EOF'
[]
EOF
run_cutover "$case_dir/done" --apply
out="$(cat "$case_dir/done/out")"
report "re-run against the finished state exits 0" "$([[ "$(cat "$case_dir/done/exit")" == "0" ]] && echo pass || echo fail)"
assert_contains "$out" "already complete" "the finished state is reported"
assert_call_count "$case_dir/done/bin/calls" "^(PATCH|POST|PUT|ISSUE-TRANSFER)" "0" "the finished state mutates nothing"
assert_call_count "$case_dir/done/bin/calls" "^git push" "0" "the finished state pushes nothing"

# --- idempotent re-run against a mid-cutover state --------------------------

# Both repos exist, the archive is not yet archived: the resume must skip
# every completed phase and finish only the archive step.
run_cutover "$case_dir/mid" --apply
fixture "$case_dir/mid" "ANY_repos_Ambiguous-Interactive_lit-ledger-archive" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger-archive", "name": "lit-ledger-archive", "visibility": "private", "private": true, "archived": false, "permissions": {"admin": true}}
EOF
fixture "$case_dir/mid" "ANY_repos_Ambiguous-Interactive_lit-ledger" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger", "name": "lit-ledger", "visibility": "public", "private": false, "archived": false, "homepage": "https://litledger.io", "allow_squash_merge": true, "allow_merge_commit": false, "allow_rebase_merge": false, "permissions": {"admin": true}, "security_and_analysis": {"secret_scanning": {"status": "enabled"}, "secret_scanning_push_protection": {"status": "enabled"}}}
EOF
fixture "$case_dir/mid" "ANY_repos_Ambiguous-Interactive_lit-ledger_private-vulnerability-reporting" <<'EOF'
{"enabled": true}
EOF
fixture "$case_dir/mid" "ANY_repos_Ambiguous-Interactive_lit-ledger_vulnerability-alerts" <<'EOF'
{"enabled": true}
EOF
fixture "$case_dir/mid" "ANY_repos_Ambiguous-Interactive_lit-ledger_automated-security-fixes" <<'EOF'
{"enabled": true, "paused": false}
EOF
fixture "$case_dir/mid" "GET_repos_Ambiguous-Interactive_lit-ledger_rulesets_per_page_100" <<'EOF'
[{"name": "Copilot review"}, {"name": "main-required-checks"}]
EOF
# both names resolve on this resume: the lit-ledger branch holds the
# fresh export history (one commit), so the rename skip is legitimate.
fixture "$case_dir/mid" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_per_page_2_sha_main" <<'EOF'
[{"sha": "0123456789abcdef0123456789abcdef01234567"}]
EOF
fixture "$case_dir/mid" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_per_page_100" <<'EOF'
[{"id": 101, "target": "branch", "enforcement": "active", "name": "Copilot review"}]
EOF
fixture "$case_dir/mid" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_101" <<'EOF'
{"name": "Copilot review", "target": "branch", "enforcement": "active", "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"]}}, "rules": [{"type": "deletion"}]}
EOF
fixture "$case_dir/mid" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_state_open_per_page_100_page_1" <<'EOF'
[]
EOF
fixture "$case_dir/mid" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_${FIXED_SHA}_check-runs_check_name_CI_20Success_per_page_100" <<'EOF'
{"check_runs": [{"name": "CI Success", "status": "completed", "conclusion": "success"}]}
EOF
run_cutover "$case_dir/mid" --apply
out="$(cat "$case_dir/mid/out")"
report "mid-cutover re-run exits 0" "$([[ "$(cat "$case_dir/mid/exit")" == "0" ]] && echo pass || echo fail)"
assert_contains "$out" "SKIP: Ambiguous-Interactive/lit-ledger is already renamed" "rename skipped"
assert_contains "$out" "SKIP: Ambiguous-Interactive/lit-ledger already exists" "create skipped"
assert_contains "$out" "SKIP: private vulnerability reporting already enabled" "PVR skipped"
assert_contains "$out" "SKIP: secret scanning and push protection already enabled" "security skipped"
assert_contains "$out" "SKIP: ruleset 'Copilot review' already exists" "ruleset replication skipped"
assert_contains "$out" "SKIP: no open issues remain" "transfers skipped"
assert_call_count "$case_dir/mid/bin/calls" "^POST orgs/Ambiguous-Interactive/repos" "1" "only the missing cloud repo is created on re-run"
assert_call_count "$case_dir/mid/bin/calls" "^ISSUE-TRANSFER" "0" "no transfers on re-run"
assert_call_count "$case_dir/mid/bin/calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger$" "0" "the public repo is never renamed back"
assert_call_count "$case_dir/mid/bin/calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger-archive$" "1" "the unfinished archive step completes"

# --- a resumed transfer keeps the prior run's map entries -------------------

# State mid-transfer: the earlier run persisted a snapshot with BOTH
# issues, moved 377, and died. The rerun loads the persisted snapshot,
# skips 377 (no longer open in the archive), moves 400, and the final map
# holds both entries.
run_cutover "$case_dir/resume" --apply --issue-map "$case_dir/map3.json"
fixture "$case_dir/resume" "ANY_repos_Ambiguous-Interactive_lit-ledger" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger", "name": "lit-ledger", "visibility": "public", "private": false, "archived": false, "homepage": "https://litledger.io", "allow_squash_merge": true, "allow_merge_commit": false, "allow_rebase_merge": false, "permissions": {"admin": true}, "security_and_analysis": {"secret_scanning": {"status": "enabled"}, "secret_scanning_push_protection": {"status": "enabled"}}}
EOF
fixture "$case_dir/resume" "ANY_repos_Ambiguous-Interactive_lit-ledger-archive" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger-archive", "name": "lit-ledger-archive", "visibility": "private", "private": true, "archived": false, "permissions": {"admin": true}}
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 400, "title": "Report release version"}]
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_400" <<'EOF'
{"state": "open"}
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_per_page_100" <<'EOF'
[{"id": 101, "target": "branch", "enforcement": "active", "name": "Copilot review"}]
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_101" <<'EOF'
{"name": "Copilot review", "target": "branch", "enforcement": "active", "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"]}}, "rules": [{"type": "deletion"}]}
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger_rulesets_per_page_100" <<'EOF'
[{"name": "Copilot review"}, {"name": "main-required-checks"}]
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 2, "title": "Report release version"}]
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger-cloud_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 1, "title": "C1: create lit-ledger-cloud"}]
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_per_page_2_sha_main" <<'EOF'
[{"sha": "0123456789abcdef0123456789abcdef01234567"}]
EOF
fixture "$case_dir/resume" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_${FIXED_SHA}_check-runs_check_name_CI_20Success_per_page_100" <<'EOF'
{"check_runs": [{"name": "CI Success", "status": "completed", "conclusion": "success"}]}
EOF
cat >"$case_dir/map3.json" <<'EOF'
{"schema": 1, "source": "Ambiguous-Interactive/lit-ledger", "destinations": {"cloud": "Ambiguous-Interactive/lit-ledger-cloud", "public": "Ambiguous-Interactive/lit-ledger"}, "cloud": {"377": "1"}, "public": {}}
EOF
cat >"$case_dir/map3.json.snapshot" <<'EOF'
{"schema": 1, "source": "Ambiguous-Interactive/lit-ledger", "issues": [{"number": 377, "title": "C1: create lit-ledger-cloud"}, {"number": 400, "title": "Report release version"}]}
EOF
run_cutover "$case_dir/resume" --apply --issue-map "$case_dir/map3.json"
out="$(cat "$case_dir/resume/out")"
report "resume run exits 0" "$([[ "$(cat "$case_dir/resume/exit")" == "0" ]] && echo pass || echo fail)"
assert_contains "$out" "resuming from the persisted snapshot" "resume loads the persisted snapshot"
assert_contains "$out" "SKIP: #377 is no longer open" "the already-moved issue is skipped"
assert_contains "$out" "transferring #400 -> Ambiguous-Interactive/lit-ledger" "the still-open issue transfers"
assert_call_count "$case_dir/resume/bin/calls" "^ISSUE-TRANSFER" "1" "only the still-open issue transfers"
map_ok=false
if jq -e '.cloud["377"] == "1"' "$case_dir/map3.json" >/dev/null \
  && jq -e '.public["400"] != null' "$case_dir/map3.json" >/dev/null; then
  map_ok=true
fi
report "resume keeps the prior entries and adds the new one" "$([[ "$map_ok" == true ]] && echo pass || echo fail)"
if [[ ! -f "$case_dir/map3.json.snapshot" ]]; then
  report "the persisted snapshot is removed after the map is written" pass
else
  report "the persisted snapshot is removed after the map is written" fail
fi

# --- fail closed: ambiguous state, both names resolve to real repos -----

fresh_source_fixtures "$case_dir/ambiguous"
fixture "$case_dir/ambiguous" "ANY_repos_Ambiguous-Interactive_lit-ledger-archive" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger-archive", "name": "lit-ledger-archive", "visibility": "private", "private": true, "archived": false, "permissions": {"admin": true}}
EOF
# the lit-ledger name still carries the source's real (long) history.
fixture "$case_dir/ambiguous" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_per_page_2_sha_main" <<'EOF'
[{"sha": "a"}, {"sha": "b"}]
EOF
run_cutover "$case_dir/ambiguous" --apply
out="$(cat "$case_dir/ambiguous/out")"
report "ambiguous dual-name state fails the run" "$([[ "$(cat "$case_dir/ambiguous/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$out" "ambiguous" "the ambiguity is the reported reason"
assert_call_count "$case_dir/ambiguous/bin/calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger$" "0" "nothing is renamed in the ambiguous state"

# --- resume through the created-but-empty public repo ------------------------

# Both names resolve, but the lit-ledger branch's commit read fails —
# GitHub's answer for an EMPTY repository, i.e. the created public repo
# before its push. That is the expected pre-push resume state: the rename
# is skipped and the run continues.
fresh_source_fixtures "$case_dir/ambig2"
fixture "$case_dir/ambig2" "ANY_repos_Ambiguous-Interactive_lit-ledger" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger", "name": "lit-ledger", "visibility": "public", "private": false, "archived": false, "homepage": "https://litledger.io", "allow_squash_merge": true, "allow_merge_commit": false, "allow_rebase_merge": false, "permissions": {"admin": true}, "security_and_analysis": {"secret_scanning": {"status": "enabled"}, "secret_scanning_push_protection": {"status": "enabled"}}}
EOF
fixture "$case_dir/ambig2" "ANY_repos_Ambiguous-Interactive_lit-ledger-archive" <<'EOF'
{"full_name": "Ambiguous-Interactive/lit-ledger-archive", "name": "lit-ledger-archive", "visibility": "private", "private": true, "archived": false, "permissions": {"admin": true}}
EOF
fixture "$case_dir/ambig2" "ANY_repos_Ambiguous-Interactive_lit-ledger_private-vulnerability-reporting" <<'EOF'
{"enabled": true}
EOF
fixture "$case_dir/ambig2" "ANY_repos_Ambiguous-Interactive_lit-ledger_vulnerability-alerts" <<'EOF'
{"enabled": true}
EOF
fixture "$case_dir/ambig2" "ANY_repos_Ambiguous-Interactive_lit-ledger_automated-security-fixes" <<'EOF'
{"enabled": true, "paused": false}
EOF
fixture "$case_dir/ambig2" "GET_repos_Ambiguous-Interactive_lit-ledger_rulesets_per_page_100" <<'EOF'
[{"name": "Copilot review"}, {"name": "main-required-checks"}]
EOF
fixture "$case_dir/ambig2" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_per_page_100" <<'EOF'
[{"id": 101, "target": "branch", "enforcement": "active", "name": "Copilot review"}]
EOF
fixture "$case_dir/ambig2" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_rulesets_101" <<'EOF'
{"name": "Copilot review", "target": "branch", "enforcement": "active", "conditions": {"ref_name": {"include": ["~DEFAULT_BRANCH"]}}, "rules": [{"type": "deletion"}]}
EOF
fixture "$case_dir/ambig2" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_state_open_per_page_100_page_1" <<'EOF'
[]
EOF
fixture "$case_dir/ambig2" "GET_repos_Ambiguous-Interactive_lit-ledger_commits_${FIXED_SHA}_check-runs_check_name_CI_20Success_per_page_100" <<'EOF'
{"check_runs": [{"name": "CI Success", "status": "completed", "conclusion": "success"}]}
EOF
run_cutover "$case_dir/ambig2" --apply
out="$(cat "$case_dir/ambig2/out")"
report "created-but-empty public repo resumes" "$([[ "$(cat "$case_dir/ambig2/exit")" == "0" ]] && echo pass || echo fail)"
assert_contains "$out" "SKIP: Ambiguous-Interactive/lit-ledger is already renamed" "the empty-repo resume skips the rename"
assert_contains "$out" "at most the fresh export commit" "the empty branch is recognized as the pre-push state"
assert_call_count "$case_dir/ambig2/bin/calls" "^PATCH repos/Ambiguous-Interactive/lit-ledger$" "0" "the public repo is never renamed back"

# --- pagination walks past an all-PR page ----------------------------------

# An intermediate page holding ONLY a pull request must not end the walk:
# the fresh fixtures put the PR alone on page 1 and the two issues on
# page 2, and the happy-path transfer count (2) proves the walk reached
# them.
fresh_source_fixtures "$case_dir/prpage"
fixture "$case_dir/prpage" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 444, "title": "A pull request", "pull_request": {"url": "x"}}]
EOF
fixture "$case_dir/prpage" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_state_open_per_page_100_page_2" <<'EOF'
[{"number": 377, "title": "C1: create lit-ledger-cloud"}, {"number": 400, "title": "Report release version"}]
EOF
fixture "$case_dir/prpage" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_377" <<'EOF'
{"state": "open"}
EOF
fixture "$case_dir/prpage" "GET_repos_Ambiguous-Interactive_lit-ledger-archive_issues_400" <<'EOF'
{"state": "open"}
EOF
run_cutover "$case_dir/prpage" --apply --issue-map "$case_dir/prpage-map.json"
report "all-PR intermediate page still transfers both issues" "$([[ "$(cat "$case_dir/prpage/exit")" == "0" ]] && echo pass || echo fail)"
assert_call_count "$case_dir/prpage/bin/calls" "^ISSUE-TRANSFER" "2" "issues on page 2 transfer despite the PR-only page 1"

# --- duplicate destination titles fail the map loudly ------------------------

fresh_source_fixtures "$case_dir/duptitles"
fixture "$case_dir/duptitles" "GET_repos_Ambiguous-Interactive_lit-ledger-cloud_issues_state_open_per_page_100_page_1" <<'EOF'
[{"number": 1, "title": "C1: create lit-ledger-cloud"}, {"number": 7, "title": "C1: create lit-ledger-cloud"}]
EOF
run_cutover "$case_dir/duptitles" --apply --issue-map "$case_dir/duptitles-map.json"
out="$(cat "$case_dir/duptitles/out")"
report "duplicate titles fail the run" "$([[ "$(cat "$case_dir/duptitles/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$out" "duplicate titles make the old→new map ambiguous" "the duplicate-title failure is the reported reason"

# --- --skip-gates builds without the gate suite ------------------------------

fresh_source_fixtures "$case_dir/nogates"
run_cutover "$case_dir/nogates" --apply --skip-gates
report "--skip-gates run exits 0" "$([[ "$(cat "$case_dir/nogates/exit")" == "0" ]] && echo pass || echo fail)"
assert_not_contains "$(cat "$case_dir/nogates/repo/scripts/export_calls")" "--gates" "export without --gates"

# --- unknown args are refused -------------------------------------------------

run_cutover "$case_dir/badarg" --frobnicate
report "unknown argument exits nonzero" "$([[ "$(cat "$case_dir/badarg/exit")" != "0" ]] && echo pass || echo fail)"
assert_contains "$(cat "$case_dir/badarg/out")" "unknown argument" "unknown argument reported"

# --- --help prints usage -------------------------------------------------------

run_cutover "$case_dir/help" --help
report "--help exits 0" "$([[ "$(cat "$case_dir/help/exit")" == "0" ]] && echo pass || echo fail)"
assert_contains "$(cat "$case_dir/help/out")" "usage: scripts/cutover/publish-public-repo.sh" "--help prints usage"

echo ""
echo "publish-public-repo tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
