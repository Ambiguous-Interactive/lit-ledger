---
name: "github-access-order-plain-git"
description: "What plain git over the configured remote can answer about GitHub with no API token: enumerate every PR via refs/pull, detect still-open PRs by matching head SHAs to live branches, extract merged PR numbers from squash-merge subjects, fetch and diff a PR branch, and push a branch — plus what git cannot do and how to hand off honestly. Use when only git transport is available and PR/branch questions arise."
metadata:
  trigger: "refs/pull, git ls-remote pull refs, pr head sha, squash merge log, compare url, fetch pull request branch, git only github, no token pr read"
  category: "core"
---

# Skill: GitHub Access Order — Plain Git

Child of [github-access-order](SKILL.md); the tier order, probes,
and rules live in the parent.

## What Plain Git Can Do

GitHub publishes every pull request as a ref on the normal remote, so an
SSH-only checkout with no API token can still answer most PR questions.

**Enumerate every PR ever opened:**

```bash
git ls-remote origin 'refs/pull/*/head'
```

**Identify which PRs are still open.** A merged or closed PR keeps its
`refs/pull/N/head` ref forever, so reachability is not the test — and with
squash merges the head is never an ancestor of `main` even when merged. The
reliable signal is that an open PR's head SHA is also the tip of a live remote
branch (closed PRs normally have their branch deleted):

```bash
git ls-remote --heads origin > /tmp/heads.txt
while read -r sha ref; do
  n="${ref#refs/pull/}"; n="${n%/head}"
  branch="$(awk -v s="$sha" '$1 == s { print $2 }' /tmp/heads.txt)"
  [ -n "$branch" ] && echo "PR #$n -> ${branch#refs/heads/}"
done < <(git ls-remote origin 'refs/pull/*/head')
```

**Cross-check against merged PRs.** This repo squash-merges with a `(#N)`
subject suffix, so the merged set is readable from the log:

```bash
git log origin/main --pretty=%s | grep -oE '\(#[0-9]+\)$' | tr -d '(#)'
```

**Read a PR's contents without any token:**

```bash
git fetch origin "refs/pull/<N>/head:pr-<N>"
git diff origin/main...pr-<N>
git log --oneline origin/main..pr-<N>
```

**Push a branch** — the ordinary path, and the prerequisite for any PR:

```bash
git push -u origin <branch>
```

The push response prints a ready-made compare URL for the new branch.

### What Git Cannot Do

Creating, merging, or commenting on PRs, reading issues, and reading CI
check status all require GitHub access. When only git is available, finish the work, push the branch,
and hand the user the compare URL plus what still needs a credentialed step.
Say so plainly rather than reporting the task as complete.

## Related Skills

- [github-access-order](SKILL.md) — parent skill: tier order, probes,
  and rules.
- [github-access-order-pr-workflows](../github-access-order-pr-workflows/SKILL.md) —
  merge and handoff workflows once a credentialed tier is available.
- [git-safe-operations](../git-safe-operations/SKILL.md) — git index/hook
  safety.
