# ADR 0011: Open-source repo, official apps and the private litledger.io cloud

## Decision

Lit Ledger ships in two repositories. No code is synced between them.

| Repository                               | Visibility    | Holds                                                                                                                                                                                                      |
| ---------------------------------------- | ------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Ambiguous-Interactive/lit-ledger`       | Public, MIT-0 | Go server, web UI, self-host supervisor and compose files, protocol (`docs/openapi.yaml`, OPDS, KOSync), `packages/api-client`, `packages/domain`, `apps/mobile` (the official apps), ADRs, `.llm/` skills |
| `Ambiguous-Interactive/lit-ledger-cloud` | Private       | Infrastructure as code for the `litledger.io` deployment, deploy pipeline, runbooks, internal plans, and agent session logs (`progress/`)                                                                  |

The cloud runs the **unmodified public container image, pinned by digest**.
Its value is operations, not proprietary features. Nothing private imports
the server: the server's packages live under `internal/`, which another Go
module cannot import. So there is no two-way sync, and no need for Copybara
or Josh. Those tools fit repos that share source.
[Open Core Ventures](https://opencoreventures.com/blog/2023-09-19-open-core-split-based-on-features-not-codebase/)
[Josh](https://github.com/josh-project/josh)
[Dagster on Copybara](https://dagster.io/blog/monorepos-the-hub-and-spoke-model-and-copybara)

### License

The public repo uses **MIT-0** (MIT No Attribution); plain MIT is the
fallback. No GPL-family code is linked into a shipped artifact unless a
dependency forces it. A CI gate enforces this (#361). Calibre is
GPL-3.0, but it runs as a separate container, which is aggregation rather
than linking. AGPL with a CLA was considered and rejected. AGPL would stop a
closed hosted fork, as at Bitwarden and Immich, but the owner chose adoption
and simplicity. The cloud competes on operations.
[Bitwarden license FAQ](https://github.com/bitwarden/server/blob/main/LICENSE_FAQ.md)

### Publication

The public repo starts from a **fresh single commit** of a verified export.
Two alternatives were rejected:

- **Squashing in place.** Old commits stay reachable as dangling objects.
  [TruffleSecurity](https://trufflesecurity.com/blog/securely-open-sourcing-on-github)
- **Flipping the existing repo public.** Every commit, branch, PR ref, review
  thread and Actions log becomes public, including commits pushed to private
  forks.
  [GitHub docs](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/working-with-forks/what-happens-to-forks-when-a-repository-is-deleted-or-changes-visibility)

The cutover goes in this order:

1. Rename the current repo to `lit-ledger-archive` and archive it as
   read-only.
2. Create the public `lit-ledger` and push the export.
3. Move open issues with `gh issue transfer`.

Session logs never enter the public repo.

### Hosting

The cloud has a **single tenant**: the owner's family, who can invite
other users through the existing invitation flow (ADR 0005).

| Host                            | Purpose                                                            |
| ------------------------------- | ------------------------------------------------------------------ |
| `litledger.io`                  | Project, self-hosting and protocol docs; privacy and support pages |
| `library.litledger.io`          | The family instance                                                |
| `demo` library on that instance | Public-domain books and a reviewer-only account for App Review     |

App Review asks for a working demo account or demo mode.
[App Review Guidelines 2.1](https://developer.apple.com/app-store/review/guidelines/)

The infrastructure keeps the costed low-cost EC2 + private RDS + S3 design
from PLAN Phase 10. App Runner stopped accepting new customers on
2026-04-30.
[App Runner availability](https://docs.aws.amazon.com/apprunner/latest/dg/apprunner-availability-change.html)
ECS Express Mode is the documented scale-up path.
[ECS Express Mode](https://aws.amazon.com/about-aws/whats-new/2025/11/announcing-amazon-ecs-express-mode)
Multi-tenant hosting is deferred.

### Apps that work with any server

The official apps accept any server URL, as Bitwarden's do. They check
compatibility through an unauthenticated `GET /api/server-info` capability
document (#364) before sign-in.
[Bitwarden self-hosted clients](https://bitwarden.com/help/change-client-environment/)
The protocol contract is `docs/openapi.yaml`. A two-way parity test (#363)
stops routes from shipping undocumented.

Two capabilities are deferred:

- A push relay for the official apps' notification credentials (#387).
- Sign-in without an OIDC provider (#388).

## Baseline at decision time (`a11e04c`, 2026-12-04)

| Area           | Measurement                                                                                                                                                            |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Protocol       | `docs/openapi.yaml` documents 38 paths (56 operations). `internal/api/router.go` registers about 232 routes. The parity test checks only that documented routes exist. |
| Discovery      | There is no version or capability endpoint.                                                                                                                            |
| History        | A pattern sweep of 522 refs found 0 secrets. The `supervisor` binary (11.4 MB) is tracked, and a 14.9 MB `server` binary is in history.                                |
| Internal files | `progress/` holds 331 files (2.2 MB).                                                                                                                                  |
| Cloud          | There is no infrastructure as code. `cmd/server/main.go` always opens SQLite. The S3 provider returns "not implemented".                                               |
| Mobile         | `apps/mobile` is Expo 58 with server-URL entry and OIDC/PKCE sign-in only. There is no `eas.json`. The bundle id is `com.wallstopstudios.litledger`.                   |

## Owner decisions and automation (2026-12-04)

**Identifiers and license**

- **Go module:** `github.com/Ambiguous-Interactive/lit-ledger`, with the
  org's exact case.
- **Bundle id:** `io.litledger.app`.
- **License holder:** "Ambiguous Interactive", as in `signal-fish-server`.
- **AWS SDK:** the AWS SDK for Go v2 is approved for the S3 provider.
- **Design-system image:** the pasted image in `design-system/uploads/` came
  from an owner Claude Design session, so it may be published.

**Zero-touch rule**

Agents automate every step with the agent GitHub token or Actions secrets,
including repo creation, rename, archive, rulesets and issue transfer. A
manual step is allowed only where no vendor API exists:

- `litledger.io` uses Squarespace Domains nameservers, and Squarespace offers
  no DNS API. The owner switches them to Route53 once.
- Apple's API cannot create an App Store Connect app record.
  [Apps API](https://developer.apple.com/documentation/appstoreconnectapi/apps)
- A new Google Play app is created in Play Console before automated uploads.
  [Expo Android submit](https://docs.expo.dev/submit/android-manual/)

**Cloud repo and deploys**

- **Deploys run only from `lit-ledger-cloud`.** That covers the server and
  both app stores. Secrets never reach the public repo or fork PRs. The
  public repo publishes signed GHCR images with `GITHUB_TOKEN` only.
- **Infrastructure is AWS CDK in TypeScript,** ported from
  `signal-fish-cloud`, not new Terraform. That repo already deploys the same
  shape in this account:
  - `us-west-1`
  - Graviton EC2 and private RDS `db.t4g.micro`
  - S3, no NAT
  - Cognito and a Budget
  - a GitHub OIDC deploy role
- **Secret values can't be copied between repos,** so `lit-ledger-cloud`
  gets its own OIDC role. A dispatchable workflow in `signal-fish-cloud`
  creates it with that repo's existing credentials. No long-lived keys move.
- **Identity:** a Cognito user pool with native email accounts and passkeys
  is the OIDC issuer for the family instance. Invitations gate membership.
- **App builds:** iOS and Android build on GitHub runners with
  `expo prebuild` and fastlane, using the App Store Connect API key. No Expo
  account is required.

## Consequences

- PLAN.md's focus queue orders the work. Tracker #360 mirrors it.
- The Phase 10 AWS spec and its cost-contract lint move to `lit-ledger-cloud`
  (#377).
- Permanent identifiers (the Go module path and the store bundle id) are
  fixed before the first public release (#369).
