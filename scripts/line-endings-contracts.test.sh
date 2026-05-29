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

# Walk tracked files. For each, ask git whether it's binary (either via the
# `binary` attribute or `-text`). Skip those. For the rest, read INDEX bytes
# via `git show :path` and grep for any CR — that catches both CRLF and lone
# CR. We do per-file calls; the tree is small enough that batch perf is not
# a concern (and clearer error attribution outweighs the gain).
# Materialize the file list up front so a per-path SIGPIPE in the inner
# pipelines (e.g. `git show | grep -q`) cannot turn the outer `git ls-files`
# producer into a confusing whole-script exit 141.
mapfile -t tracked_paths < <(git ls-files)

for path in "${tracked_paths[@]}"; do
    [[ -z "$path" ]] && continue

    # Skip if marked binary or text=unset in .gitattributes.
    attrs=$(git check-attr binary text -- "$path" 2>/dev/null || true)
    if grep -qE ': binary: set$' <<<"$attrs"; then
        continue
    fi
    if grep -qE ': text: unset$' <<<"$attrs"; then
        continue
    fi

    # Read index bytes. `git show :path` always emits LF for text blobs
    # (it bypasses worktree autocrlf normalization), so any CR we see here
    # is genuinely stored in the object database.
    blob=$(git show ":$path" 2>/dev/null || true)
    [[ -z "$blob" ]] && continue

    # Detect any CR byte via bash string match (no spawn, no pipe).
    if [[ "$blob" == *$'\r'* ]]; then
        # shellcheck disable=SC2016
        contract_record_failure \
            "tracked text file has CR/CRLF in the git index ($path); strip with: printf '%s' \"\$(git show :$path | tr -d '\\r')\" > $path && git add $path" \
            "$path" \
            "line-ending" \
            "CR byte present in index blob"
    fi
done

contract_finish
