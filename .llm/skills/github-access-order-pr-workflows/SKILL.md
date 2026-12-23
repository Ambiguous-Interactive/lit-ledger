---
name: "github-access-order-pr-workflows"
description: "PR workflows for the credentialed tiers of GitHub access: minimizing GitHub API calls (batched sweeps, event-driven watches, rate-limit backoff), merging a green PR through the connector with --match-head-commit verification, and handing off to the VSCode GitHub extension correctly (the code shim cannot --open-url; hand over the compare URL). Use when merging PRs, watching CI, or handing a PR to the user's editor."
metadata:
  trigger: "minimize api calls, rate limit backoff, merge green pr, gh pr merge match-head-commit, squash merge, vscode extension handoff, compare url, code --open-url, CI watch"
  category: "core"
---

# Skill: GitHub Access Order — PR Workflows

Child of [github-access-order](SKILL.md); the tier order, probes,
and rules live in the parent.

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

## Merge a green PR

Standing authorization covers in-scope PRs. Continue through the merge when
the PR is open and ready, all [pre-merge gates](../mandatory-gates/SKILL.md#tier-3-full-verify--pre-merge)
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

## Related Skills

- [github-access-order](SKILL.md) — parent skill: tier order, probes,
  and rules.
- [github-access-order-plain-git](../github-access-order-plain-git/SKILL.md) —
  the git-only techniques that avoid API calls entirely.
- [mandatory-gates](../mandatory-gates/SKILL.md) — the pre-merge gates
  referenced above.
- [ci-single-gate](../ci-single-gate/SKILL.md) — what the required
  status check means.
