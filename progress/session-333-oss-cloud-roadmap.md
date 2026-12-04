# Session 333 · Roadmap for the public repo, litledger.io cloud and mobile apps

The owner asked how close Lit Ledger is to a three-way split: an open-source
server and protocol, official mobile apps for any server, and a private AWS
cloud. They also asked how to split the code and whether to rewrite history.
This session wrote the roadmap and its tracking state. Later `/goal` sessions
run it, one item at a time. No product code changed.

## Owner decisions

The decisions are recorded in [ADR 0011](../docs/adr/0011-open-source-cloud-split.md).

| Topic        | Decision                                                                                        |
| ------------ | ----------------------------------------------------------------------------------------------- |
| License      | Nothing GPL unless a dependency forces it. MIT-0 preferred, MIT acceptable.                     |
| Publishing   | The public repo starts from a fresh single initial commit.                                      |
| Cloud        | A single tenant for the family, with invitations, at `litledger.io`. Cloud and apps come first. |
| Session logs | Dropped from public repos; they may stay in a private repo.                                     |

## Measurements at `a11e04c`

| Area              | Command or reading                                                                                                             | Result                                                                                                         |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------- |
| Protocol coverage | Count `.GET(`/`.POST(`/... registrations in `internal/api/router.go` against `^  /` paths in `docs/openapi.yaml`               | About 232 routes vs 38 documented paths (56 `operationId`s).                                                   |
| Parity test       | Read `internal/api/openapi_route_parity_contract_test.go`                                                                      | Checks only that documented routes exist.                                                                      |
| History           | `git rev-list --all` with pattern greps for AKIA, private-key headers, `ghp_`, `github_pat_`, `sk-`, `xox*-`, and `.env` files | 522 refs, 0 secrets.                                                                                           |
| Large files       | Same history sweep                                                                                                             | `supervisor` (11.4 MB) is still tracked. A 14.9 MB `server` binary was removed in #20.                         |
| Internal files    | `progress/`                                                                                                                    | 331 files, 2.2 MB.                                                                                             |
| Database          | `cmd/server/main.go:120`                                                                                                       | `db.NewDB(cfg.DBPath, ...)` only, so the server always uses SQLite.                                            |
| Storage           | `internal/storage`                                                                                                             | The S3 provider returns "not implemented".                                                                     |
| Mobile            | `apps/mobile`                                                                                                                  | About 1,500 lines covering connect and sign-in only. No `eas.json`. Bundle id `com.wallstopstudios.litledger`. |

## Research that informed the choices

- [Squashing does not hide old commits; start a fresh repo](https://trufflesecurity.com/blog/securely-open-sourcing-on-github)
- [Making a repo public exposes all commits and Actions logs](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/working-with-forks/what-happens-to-forks-when-a-repository-is-deleted-or-changes-visibility)
- [Open core: split by features, not by codebase](https://opencoreventures.com/blog/2023-09-19-open-core-split-based-on-features-not-codebase/).
  Here the paid value is operations, so the cloud runs the unmodified image.
- [Josh](https://github.com/josh-project/josh) and
  [Copybara at Dagster](https://dagster.io/blog/monorepos-the-hub-and-spoke-model-and-copybara)
  sync shared source. No sync is needed because no private code imports the
  server.
- [Bitwarden's in-repo license split](https://github.com/bitwarden/server/blob/main/LICENSE_FAQ.md)
  and [self-hosted server URLs in its clients](https://bitwarden.com/help/change-client-environment/)
- [App Runner closed to new customers on 2026-04-30](https://docs.aws.amazon.com/apprunner/latest/dg/apprunner-availability-change.html).
  [ECS Express Mode](https://aws.amazon.com/about-aws/whats-new/2025/11/announcing-amazon-ecs-express-mode)
  is the scale-up path. The Phase 10 low-cost EC2 design stays the default.
- [App Review 2.1 requires a demo account](https://developer.apple.com/app-store/review/guidelines/).
  A reviewer-only `demo` library on the family instance provides it.

## Tracking state created

- The PLAN.md "Focus queue" lists 26 items across four lanes: O (publish),
  S (server), C (cloud) and M (mobile). It also has a "Waiting on the owner"
  list.
- Tracker [#360](https://github.com/Ambiguous-Interactive/lit-ledger/issues/360).
- Item issues #361 through #386, each with a Hypothesis / Metric / Baseline /
  Gate / Next block.
- Deferred #387 (push relay) and #388 (sign-in without an OIDC provider).
- Labels `lane:oss`, `lane:server`, `lane:cloud`, `lane:mobile`, `lane:defer`
  and `focus-tracker`.
- GOAL.md now has tracks, a session loop and the issue-block convention.
  `.llm/prompts/goal.md` holds the `/goal` kickoff text, modeled on
  `Ambiguous-Interactive/vibe-games`.

Next item: **O1** (#361).
