---
name: "github-access-order"
description: "Reaching GitHub for PRs, issues, CI status, or review feedback — try the VSCode connector, then git, then gh"
metadata:
  trigger: "github, pull request, pr, issue, gh cli, vscode github extension, connector, remote, refs/pull, dependabot, review feedback"
  category: "core"
---

# Skill: GitHub Access Order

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
   [What Plain Git Can Do](../github-access-order-plain-git/SKILL.md#what-plain-git-can-do).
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

## Rules

1. Probe the tiers in order before declaring a GitHub task blocked.
2. Never work around a missing credential by harvesting a token out of the
   editor's secret storage, a keyring, or another process's environment.
3. Never ask the user to paste a token, OAuth code, or callback URL into the
   session. Point them at `gh auth login`, the VSCode GitHub sign-in, or the
   connector settings instead.
4. State which tier you used and what remains blocked.

---

## Children

| Child                                                                            | Covers                                                                                                  |
| -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| [github-access-order-plain-git](../github-access-order-plain-git/SKILL.md)       | What plain git can answer without any token: enumerate PRs, open/merged detection, read a PR diff, push |
| [github-access-order-pr-workflows](../github-access-order-pr-workflows/SKILL.md) | API-call frugality, merging a green PR, and handing off to the VSCode extension                         |

---

## Related Skills

- [github-access-order-plain-git](../github-access-order-plain-git/SKILL.md) —
  the git-only techniques for tier 2.
- [git-safe-operations](../git-safe-operations/SKILL.md) — git index/hook safety
- [ci-single-gate](../ci-single-gate/SKILL.md) — what the required status check means
- [mandatory-gates](../mandatory-gates/SKILL.md) — gates to run before handoff
