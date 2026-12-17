# Skill: GitHub Access Order

<!-- trigger: github, pull request, pr, issue, gh cli, vscode github extension, connector, remote, refs/pull, dependabot, review feedback | Reaching GitHub for PRs, issues, CI status, or review feedback — try the VSCode connector, then git, then gh | Core -->

**Trigger**: Any task that needs GitHub state — opening or updating a PR,
reading issues, checking CI status, collecting reviewer feedback, or merging.

---

## Order Of Preference

Try these in order. Do not jump to `gh` because it is the most familiar.

1. **VSCode GitHub extension / connector** — when the session exposes a GitHub
   MCP tool, or the editor's GitHub extension can be driven. It reuses the
   editor's existing OAuth session, so there is no separate token to provision
   and nothing to leak into shell history.
2. **`git` over the configured remote** — always available wherever the repo is
   checked out. Covers far more than most agents assume; see
   [What Plain Git Can Do](#what-plain-git-can-do).
3. **`gh` CLI** — last resort. It needs its own credential
   (`gh auth login` / `GH_TOKEN`) that the other two paths do not, and in a
   fresh dev container it is typically installed but unauthenticated.

Rationale: each step down the list adds a credential the environment may not
have. Steps 1 and 2 work with what the user already authorized.

### Owner-provisioned token in `.env.local`

The owner may provision a token in the gitignored `.env.local` as
`GITHUB_PERSONAL_ACCESS_TOKEN`. That is an authorized credential for tier 3,
and for git over HTTPS when the SSH remote fails host-key verification. Load
it per command and never print it. Do not `cat`, `grep` or echo the file:
inspect it only through output that hides values, such as line counts or
variable names.

```bash
set -a && . ./.env.local >/dev/null 2>&1 && set +a \
  && export GH_TOKEN="$GITHUB_PERSONAL_ACCESS_TOKEN" && gh issue list
# git over HTTPS through gh's credential helper (no token in argv or config):
git -c credential.helper= -c 'credential.helper=!gh auth git-credential' \
  push https://github.com/Ambiguous-Interactive/lit-ledger.git HEAD:refs/heads/<branch>
```

## Minimize GitHub API Calls

- Use the worktree and local Git history for files, diffs, and commit
  inspection. Fetch remote refs with Git when that transport is available.
- Request current issues, open PRs, CI, and review feedback only when they
  inform the next action. Start with paginated issue and PR lists. Reuse
  those results and read individual objects when a decision requires more detail.
- Prefer consolidated queries and send separate requests serially. For a PR,
  collect checks, inline review threads, submitted reviews, and conversation
  comments in one sweep. Reuse evidence for the same head SHA. Follow
  pagination and fetch failed job details only when investigating a failure.
- Batch verified fixes in one push. While checks run, prefer one event-driven
  completion watch. If polling is needed, use status-only reads at least one
  minute apart, including reads by a watch that polls. Refresh the full sweep
  for the merge decision. Confirm the merge and the resulting main CI.
- On a rate-limit response, wait for GitHub's retry or reset time. If neither
  is provided, wait at least a minute, back off on repeated throttling, and
  bound retries. After an ambiguous write failure, read back the target
  before resending the write.
  [GitHub API best practices](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)

---

## Checking What Is Available

```bash
# 1. Connector: is a GitHub MCP tool exposed to this session?
#    Search the deferred tool list for "github pull request issue" before
#    assuming there is none.

# 2. VSCode extension present?
ls ~/.vscode-server/extensions/ | grep -i 'github.vscode-pull-request-github'

# 3. git remote reachable?
git ls-remote --heads origin >/dev/null && echo "git remote OK"

# 4. gh authenticated? (exit 1 = installed but unauthenticated)
gh auth status >/dev/null 2>&1 && echo "gh OK"
```

Report which tier you landed on when you tell the user what you did. "`gh` is
unauthenticated so I used git" is useful; silently failing is not.

---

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

---

## Merge a green PR

Standing authorization covers in-scope PRs. Continue through the merge when
the PR is open and ready, all [pre-merge gates](./mandatory-gates.md#tier-3-full-verify--pre-merge)
pass on the current revision, and review feedback is resolved.

1. Read the PR's current head SHA, its required check conclusions, and its
   review threads through the connector. Confirm that `CI Success` explicitly
   succeeded and that GitHub allows merging.
2. Squash-merge through the connector with that SHA as the expected head. If
   the connector cannot merge, use the authenticated fallback below. GitHub's
   branch protections apply in both cases.
3. Fetch the PR again to confirm it is merged and record the merge commit.
   If the revision changed, check the new revision before retrying. If access
   or branch protection blocks the merge, report the specific blocker.

```bash
gh pr merge "$pr_number" --repo "$repository" --squash --match-head-commit "$verified_sha"
```

## Handing Off To The VSCode Extension

The extension being installed does not make it driveable from a shell. In a
dev container the `code` on PATH is the VSCode Remote shim, which supports
`--goto`, `--diff`, and extension management but **not** `--open-url` — it
prints `Ignoring option 'open-url': not supported for code.` and exits 0, so a
handoff attempt looks like it worked while doing nothing. Do not report success
on that exit code.

The working handoff is to hand the user the compare URL, which `git push`
already prints for a new branch, and let them open the extension's
**Create Pull Request** view in the editor (it is already signed in):

```text
https://github.com/<owner>/<repo>/compare/main...<branch>?expand=1
```

---

## Rules

1. Probe the tiers in order before declaring a GitHub task blocked.
2. Never work around a missing credential by harvesting a token out of the
   editor's secret storage, a keyring, or another process's environment.
3. Never ask the user to paste a token, OAuth code, or callback URL into the
   session. Point them at `gh auth login`, the VSCode GitHub sign-in, or the
   connector settings instead.
4. State which tier you used and what remains blocked.

---

## Related Skills

- [git-safe-operations](./git-safe-operations.md) — git index/hook safety
- [ci-single-gate](./ci-single-gate.md) — what the required status check means
- [mandatory-gates](./mandatory-gates.md) — gates to run before handoff
