#!/usr/bin/env bash
set -euo pipefail

# Tracked-file line-ending contract. Verifies:
#   1. .gitattributes exists and carries the load-bearing `* text=auto eol=lf`
#      directive that defends against Git for Windows' default
#      core.autocrlf=true rewriting LF -> CRLF on checkout.
#   2. No tracked text file currently holds a CR/CRLF byte in the git INDEX
#      (the worktree may legitimately show CRLF on Windows during a checkout
#      that pre-dated this contract — we key on index bytes because those
#      are what every git operation hands to downstream consumers).
#
# Failure mode this guards against: byte-exact generators
# (cmd/generate-postgres-contract-step, cmd/generate-settings-registry) and
# their contract tests hard-reject CRLF input. Without this contract, a
# single LF-introducing edit on Windows could silently land CRLF in the
# index and pass review (since the worktree-vs-index diff hides under
# autocrlf), then explode in CI on the next byte-equality check.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

contract_init "tracked text-file line-ending contracts"

GITATTRIBUTES="$REPO_ROOT/.gitattributes"
contract_assert_file_exists "$GITATTRIBUTES" \
    ".gitattributes must exist to pin LF line endings repo-wide"

# The load-bearing wildcard. Without `* text=auto eol=lf` the autocrlf
# default on Windows reintroduces CRLF on every fresh checkout.
assert_pattern_in_file '^\* text=auto eol=lf' \
    ".gitattributes must contain '* text=auto eol=lf' (the repo-wide LF anchor)" \
    "$GITATTRIBUTES"

# Read index bytes with git's own binary heuristic. `--cached` keeps the
# contract tied to committed bytes, `-I` skips binary blobs without loading
# NUL-bearing data into Bash strings, and `-z` keeps odd path names intact.
cr_scan=""
if ! contract_assign_temp_file \
    cr_scan \
    "line-ending CR scan temp file must be creatable" \
    "." \
    "tempfile"; then
    contract_finish
fi
if git grep --cached -I -z -l $'\r' -- . > "$cr_scan"; then
    :
else
    grep_status=$?
    if [[ "$grep_status" -ne 1 ]]; then
        contract_record_failure \
            "failed to scan tracked index text files for CR bytes" \
            "." \
            "line-ending" \
            "git grep --cached -I -z -l exited $grep_status"
    fi
fi
cr_paths=()
while IFS= read -r -d '' path; do
    cr_paths+=("$path")
done < "$cr_scan"
rm -f "$cr_scan"

for path in "${cr_paths[@]}"; do
    [[ -z "$path" ]] && continue
    attrs=$(git check-attr binary text -- "$path" 2>/dev/null || true)

    # Defensive double-check: explicit binary/-text attributes win even if a
    # future git-grep behavior change reports the path.
    if grep -qE ': binary: set$|: text: unset$' <<<"$attrs"; then
        continue
    fi

    contract_record_failure \
        "tracked text file has CR/CRLF in the git index ($path); normalize it with: perl -0pi -e 's/\\r//g' $path && git add $path" \
        "$path" \
        "line-ending" \
        "CR byte present in index blob; attrs: ${attrs//$'\n'/; }"
done

contract_finish
