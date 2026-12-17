#!/usr/bin/env bash
set -euo pipefail

# ci-select-export-context.sh — set LIT_LEDGER_PUBLIC_EXPORT=1 in
# GITHUB_ENV when the checkout is the public export tree (Focus item O7,
# #376; guardrails from O6a, #373).
#
# The public repo (the export tree) tracks .public-export.json, and the
# guardrails that read the files the export excludes (PLAN.md, GOAL.md,
# progress/) treat those files as not applicable only under the export
# signal. The signal must NOT be derivable from an untrusted change:
# a pull request that adds the file — today, or merged first and relied
# on later — would otherwise unlock the export-only exceptions in the
# source repository and sail a PLAN.md deletion past the strict
# contracts. Nothing inside the tree is trust-worthy, so the decision
# reads the repository's history instead: the public repo's history is
# EXACTLY ONE root commit — the fresh export commit produced by
# scripts/export-public-tree.sh — and its subject is the builder's fixed
# marker. A source-repository checkout keeps its long private history,
# and merging an unrelated history in (a second root, whatever its
# subject) fails the exactly-one-root requirement, so no PR can reach
# export context here.
#
#   - no .public-export.json in the checkout          -> source context;
#   - exactly one root commit carrying the marker     -> export context;
#   - anything else (multiple roots, another subject,
#     or a failed history read)                       -> source context.
#
# Caller requirements: GITHUB_ENV must be set (CI provides it); the
# checkout must carry full history (fetch-depth: 0) so the root commit
# resolves.

readonly EXPORT_COMMIT_MARKER="Lit Ledger public export"

if [[ -z "${GITHUB_ENV:-}" ]]; then
    echo "ci-select-export-context: GITHUB_ENV must be set (this script runs inside GitHub Actions)" >&2
    exit 1
fi

if [[ ! -f .public-export.json ]]; then
    echo "ci-select-export-context: no .public-export.json; source context"
    exit 0
fi

# Read up to two roots: one root is the export shape; two or more mean
# unrelated history was merged in, and the checkout cannot be trusted as
# the export tree.
roots="$(git rev-list --max-parents=0 HEAD 2>/dev/null | head -n 2 || true)"
root_count="$(grep -c . <<<"$roots" || true)"
if [[ "$root_count" != "1" ]]; then
    echo "ci-select-export-context: expected exactly one root commit, found ${root_count:-0}; strict source context applies"
    exit 0
fi

root_commit="$roots"
root_subject="$(git log -1 --format=%s "$root_commit" 2>/dev/null || true)"
if [[ "$root_subject" == "$EXPORT_COMMIT_MARKER"* ]]; then
    echo "ci-select-export-context: root commit $root_commit is the fresh export commit; export context"
    echo "LIT_LEDGER_PUBLIC_EXPORT=1" >>"$GITHUB_ENV"
else
    echo "ci-select-export-context: root commit $root_commit is not the export commit; strict source context applies"
    exit 0
fi
