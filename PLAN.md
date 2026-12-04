# Lit Ledger North Star Action Plan

> **What this file is:** the remaining work to evolve lit-ledger from a
> local-first library manager into a secure, self-hosted family library
> platform with web, iOS, Android, OPDS/plugin integrations, AWS production
> deployment, and safe media storage.
>
> **What this file is not:** a work log or a knowledge base. Finished work
> lives in `progress/session-NNN-*.md` and `CHANGELOG.md`. Durable
> build-context lives in `.llm/context.md` and `.llm/skills/`. Architectural
> rationale lives in `docs/adr/`. Completing an item means deleting it from
> here, not checking a box — see
> [.llm/skills/lean-planning-docs.md](./.llm/skills/lean-planning-docs.md),
> enforced by `make lint-plan-leanness`.
>
> Plan work lands through PRs. Agents merge in-scope PRs once the current
> revision passes the [pre-merge gates](.llm/skills/mandatory-gates.md#tier-3-full-verify--pre-merge)
> and review feedback is resolved. The merge requires no separate owner approval.

## Focus queue

Tracker: [#360](https://github.com/Ambiguous-Interactive/lit-ledger/issues/360).
Goal, tracks, and session loop: [GOAL.md](./GOAL.md). Kickoff prompt:
[.llm/prompts/goal.md](./.llm/prompts/goal.md). Decisions:
[ADR 0011](./docs/adr/0011-open-source-cloud-split.md).

Take the first item that is not blocked. Its issue carries the
Hypothesis / Metric / Baseline / Gate / Next block; read it first. When the
item's whole gate passes, delete its line here in the PR that lands it, and
the tracker shows it checked. Split an item that cannot fit one session into
lettered items in place. `[owner]` items wait on the list below.

- [ ] **O1** License gate: CI fails on copyleft in shipped artifacts (#361).
- [ ] **O2** Secret-scan gate on pushes and the public export (#362).
- [ ] **S1** Two-way OpenAPI parity with a shrink-only allowlist (#363).
- [ ] **S2** `GET /api/server-info` capability endpoint (#364).
- [ ] **O3** Relicense to MIT-0 (Ambiguous Interactive); DCO, SECURITY, CoC (#365).
- [ ] **S3a** Boot on Postgres via `DB_DIALECT`/`DATABASE_URL`; measure gap (#366).
- [ ] **M1** Mobile data layer, server compatibility check, `eas.json` (#367).
- [ ] **S3b** Close the Postgres parity gap from S3a; split as needed (#368).
- [ ] **O4** Module `github.com/Ambiguous-Interactive/lit-ledger`, id `io.litledger.app` (#369).
- [ ] **O5** Untrack binaries; public export exclusion manifest (#370).
- [ ] **S4** S3 storage provider on the approved AWS SDK for Go v2 (#371).
- [ ] **M2** Mobile library switcher, browse, and search (#372).
- [ ] **O6** Build and verify the public export tree (#373).
- [ ] **S6** Default native redirect for the official app (#374).
- [ ] **M3** Mobile book detail; open in an external reader (#375).
- [ ] **O7** Scripted zero-touch cutover to the public repo, fresh commit (#376).
- [ ] **C1** Create and bootstrap private `lit-ledger-cloud` via the API (#377).
- [ ] **C0** Own AWS OIDC deploy role, provisioned from signal-fish-cloud (#390).
- [ ] **C2** Port signal-fish-cloud's CDK app to the low-cost stack (#378).
- [ ] **M4** Mobile progress, status, and invite deep links (#379).
- [ ] **C3** Zero-downtime deploy with automatic rollback (#380).
- [ ] **S5** Production config guard, readiness, DB job leases (#381).
- [ ] **C4** `[owner: nameservers]` Go live at `library.litledger.io` (#382).
- [ ] **M5** Mobile settings, account deletion, server switching (#383).
- [ ] **C5** Backups, restore drill, budgets, alarms (#384).
- [ ] **M6** `[owner: app record]` iOS: fastlane TestFlight and App Store (#385).
- [ ] **M6b** `[owner: Play setup]` Android: Play internal-track builds (#391).
- [ ] **C6** `litledger.io` docs and self-hosting site (#386).

Deferred (`lane:defer`): push relay (#387), sign-in without an OIDC
provider (#388), multi-tenant hosting.

### Waiting on the owner

Zero-touch rule: agents automate every step through the agent GitHub token
or GitHub Actions secrets. Only steps with no vendor API wait here.

- C4: switch the `litledger.io` nameservers at Squarespace Domains to the
  four Route53 servers C2 creates (posted on #382). Squarespace has no DNS API.
- M6: create the App Store Connect app record for `io.litledger.app` once.
  Apple's API cannot create apps. If the org App Store Connect key lacks App
  Manager, add a stronger key as `ASC_API_KEY*` in `lit-ledger-cloud`.
- M6b: create the Play Console app, accept its declarations, and store a
  release service account as `GOOGLE_PLAY_SERVICE_ACCOUNT_JSON`.

## North Star

A self-hosted library platform that feels as easy to use as Plex, but built
around books, reading progress, family/friend access, trusted private
libraries, open protocols, and strong operator control.

- A public, MIT-0 server and protocol in this repo, with official iOS and
  Android apps that connect to any Lit Ledger server.
- A private, single-tenant managed deployment at `library.litledger.io` for
  the owner's family and invited users, run from `lit-ledger-cloud`
  ([ADR 0011](./docs/adr/0011-open-source-cloud-split.md)).
- OIDC account login plus invite-based membership.
- Library/collection sharing with explicit roles.
- Per-user reading status, progress, reviews, recommendations, notifications,
  and preferences.
- Safe upload, storage, scanning, browsing, search, and download of personal
  library files.
- Book variants: one canonical work with multiple uploaded digital variants,
  physical holdings, Calibre imports, and source-specific editions.
- OPDS and progress-sync surfaces for reader apps and plugins.
- AWS deployment with Postgres, S3, CI/CD, health checks, rollback, backups,
  and zero-downtime-compatible migrations.

Public positioning is **a self-hosted/open-protocol library client and server
that connects to libraries users control**. Avoid positioning that sounds like
public media redistribution or app-store-hostile content sharing.

## Locked Decisions

| Area                   | Decision                                                                                                                                                     |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Monorepo               | Public monorepo: backend, web, mobile apps, shared TypeScript packages, and docs. IaC and ops live in private `lit-ledger-cloud`.                            |
| License                | MIT-0 (MIT fallback). No GPL-family code linked into shipped artifacts; enforced by a CI license gate.                                                       |
| Publication            | Public repo starts from a fresh single commit of a verified export; session logs stay private. See ADR 0011.                                                 |
| Hosting                | Single tenant at `library.litledger.io` plus a `demo` library for app review; `litledger.io` serves docs. Multi-tenant is deferred.                          |
| App identity           | Official apps accept any server URL and check `GET /api/server-info`. Bundle id `io.litledger.app`; Go module `github.com/Ambiguous-Interactive/lit-ledger`. |
| Mobile framework       | Expo / React Native, located at `apps/mobile`.                                                                                                               |
| Shared API client      | Generate TypeScript clients from `docs/openapi.yaml` into `packages/api-client`.                                                                             |
| Shared domain types    | Add `packages/domain` for TypeScript roles, enums, DTO helpers, feature flags, and client-safe constants.                                                    |
| Authentication         | OIDC account login with invite-based membership. Native/mobile auth uses authorization code with PKCE.                                                       |
| Identity key           | Store OIDC issuer + subject as the stable identity. Email is mutable profile/contact metadata.                                                               |
| Sharing model          | Libraries are the root shareable resource. Collections are optional groupings inside libraries.                                                              |
| Access model           | Membership roles: instance admin, library admin, contributor, reader, revoked.                                                                               |
| Production DB          | Postgres on AWS RDS. SQLite can remain local/single-node only if parity tests stay green.                                                                    |
| Production storage     | S3 for media and backups on AWS; local filesystem provider for development/self-hosted single-node mode.                                                     |
| Production persistence | Production app runtime is disposable: no durable app state on host; durable records live in RDS and durable blobs/backups live in S3.                        |
| Deployment             | AWS low-cost EC2 bootstrap in `us-west-1` with private RDS Postgres, S3, SSM, Route53, Caddy, and optional ECS/Fargate/ALB scale-up.                         |
| Upload safety          | Uploaded files must pass background validation/scanning before appearing anywhere user-visible.                                                              |
| Ereader interop        | OPDS for catalog/download; separate progress-sync/plugin APIs for reader integrations.                                                                       |

## Phase Status

Phases land in order; later phases depend on earlier ones and should not start
broadly until their prerequisites are stable.

| Phase                                       | Status                                        |
| ------------------------------------------- | --------------------------------------------- |
| 1. Monorepo and API contract foundation     | Landed                                        |
| 2. Resource, permission, and authz design   | Landed                                        |
| 3. Postgres and database portability        | Landed; new-resource migrations track Phase 7 |
| 4. Identity, invites, sessions, and auth    | Landed                                        |
| 5. Per-user profiles and data migration     | Landed; audit trail extends with Phase 7      |
| 6. Library membership authorization         | Landed                                        |
| 6.5 / 6.6. Design system re-baseline        | In progress — see below                       |
| 7. Background jobs, storage, uploads, media | In progress                                   |
| 8. Variants, editions, assets, and holdings | Not started                                   |
| 9. OPDS, progress sync, and plugin APIs     | In progress                                   |
| 10. Right-sized AWS production skeleton     | Not started                                   |
| 11. Mobile app v1                           | Not started                                   |
| 12. Public release and app-store readiness  | Not started                                   |

Detail for landed phases is archived in
[progress/plan-archive-completed-phases-1-through-6.6.md](./progress/plan-archive-completed-phases-1-through-6.6.md).

Standing constraints that apply to every phase are **not** repeated here:

- [.llm/skills/platform-invariants.md](./.llm/skills/platform-invariants.md) —
  security, privacy, operations, product design, and positioning rules.
- [.llm/skills/platform-test-matrix.md](./.llm/skills/platform-test-matrix.md) —
  expected coverage per surface.

## Carried-Forward Work From Landed Phases

### Family library curation

The [family-library workflow tracker](https://github.com/Ambiguous-Interactive/lit-ledger/issues/183)
orders delivery across curation, invitations, intake, and reader access.

### Auth and identity (Phase 4)

- [ ] Decide a CSRF/session strategy only if cookie sessions are ever adopted;
      N/A while the platform is bearer-token based.

### Schema and audit (Phases 3 and 5)

- [ ] Add SQLite and Postgres migrations for upload, asset, and variant
      resources as Phase 7 and Phase 8 schemas are introduced.

### Design system migration (Phases 6.5 and 6.6)

- [ ] Finish the Settings surface: backup and Calibre history tables,
      mega-backup schedule controls, and the restore/delete dialogs still
      render legacy layouts.
- [ ] Migrate the patron/reader surfaces pulled forward from later phases:
      catalog browse/search, book detail, checkout/request/hold flows, shelves,
      loans, recommendations, notifications, settings/profile, the paginated
      reader, and the audiobook player. Surfaces depending on later-phase
      backends are built against the api-client contract behind feature gating,
      with missing endpoints tracked as explicit dependencies.
- [ ] Build mobile patron parity screens in `apps/mobile/` (browse, detail,
      checkout, hold, shelf, loans, recommendations, reader, audiobook,
      settings) on the shared theme module.
- [ ] Add screenshot-baseline visual-regression coverage and extend four-theme
      route coverage to auth/onboarding, upload lifecycle, imports/exports,
      ebook sync, Calibre/source config, profile, forced-colors, and
      reduced-motion interaction states.
- [ ] Remove the `design-system-old/` tree and `design-system.zip` once the
      surface migration has consumed them.

## Phase 7: Background Jobs, Storage, Uploads, And Media Safety

### Goal

Support safe uploads and downloads of personal library files across local and
S3 storage.

### Implementation

- [ ] Implement the S3 provider for AWS. `internal/storage` already defines the
      `Provider` boundary, the optional `MultipartProvider` / `PresignProvider`
      capabilities, the `STORAGE_*` environment contract, and the local
      provider; this item is the S3 backend behind them, and it needs an owner
      decision on adding the AWS SDK as a dependency. Requirements:
  - private buckets with public access blocked.
  - least-privilege IAM for object read/write/delete/list by configured prefix.
  - server-side encryption through SSE-S3 or SSE-KMS.
  - multipart upload with presigned part URLs so large uploads bypass the Go
    server data path.
  - lifecycle cleanup for orphaned multipart uploads, quarantined objects, and
    failed-session scratch keys.
  - credentials from AWS task roles/instance identity, never persisted access
    keys in app config.
- [ ] Add a `quarantined` state and retention policy for staged objects that
      require review before removal.
- [ ] Keep durable asset metadata in the database and durable bytes in the
      storage provider: RDS/Postgres holds upload sessions, asset rows,
      ownership, authorization, scan state, checksums, sizes, and provider
      keys; S3/local holds only blob bytes and derived blobs. User-facing APIs
      never depend on absolute filesystem paths for uploaded assets.
- [ ] Add a legacy local-file migration/backfill plan:
  - discover existing `digital_files.file_path` and Calibre-oriented rows.
  - dry-run copy to the selected storage provider.
  - verify size/hash before committing `storage_assets` links.
  - resume safely after interruption.
  - keep original local paths hidden from non-admin users during and after
    migration.
- [ ] Ensure only clean, authorized assets appear in the web UI, mobile app,
      search, OPDS, downloads, recommendations, and plugin APIs.
- [ ] Extend local staging caps to configurable server and library role quotas.
- [ ] Decide how the browser authenticates native media requests. Bearer tokens
      require `fetch` before a cover or download can be rendered from a blob.
      Native lazy loading, caching, and range navigation need an auth mechanism
      available to browser-initiated requests. Short-lived signed media URLs
      move the auth boundary and require an explicit owner decision.

### Public Interfaces

- Show authorized attachments and offer downloads through mobile and reader
  interfaces.

### Acceptance Criteria

- A contributor can upload to an authorized library through S3 and retry
  after an interruption.
- The file is invisible until processing marks it clean.
- Failed/infected/quarantined files cannot be downloaded or indexed.
- S3 uploads do not proxy large file bodies through the Go server.
- AWS production refuses to boot with task-local persistent storage for media,
  backups, upload sessions, or asset metadata; RDS and S3 are the durable
  stores.
- A stopped/replaced production app runtime loses no uploaded asset bytes, scan
  state, library ownership, or backup history.
- Legacy local-path digital files can be migrated with a dry run, resumable
  execution, and hash verification.
- Web and mobile upload lifecycle UI uses the design-system status/progress
  patterns for every upload state.

### Tests

Beyond the standing storage matrix in
[.llm/skills/platform-test-matrix.md](./.llm/skills/platform-test-matrix.md):
storage config contracts rejecting local persistence in AWS production mode,
S3 integration tests against an S3-compatible endpoint plus an opt-in real AWS
smoke test, legacy migration dry-run/resume/hash-verification tests, failed
scanner and metadata-extractor tests, and UI tests for upload lifecycle
transitions, retry affordances, and quarantined/failed visibility.

## Phase 8: Variants, Editions, Assets, And Holdings

### Goal

Support one canonical work with multiple digital variants, physical copies,
Calibre imports, and user uploads.

### Implementation

- Keep `books` as canonical work-like records and keep/extend `editions` for
  format/source-specific edition metadata.
- Add a separate asset/copy layer: digital assets for uploaded/imported files,
  and physical holdings for owned copies.
- Track for digital variants: asset ID, edition ID, uploader, owning library,
  source, storage key, file hash, format, quality metadata, scan status, and
  superseded-by/duplicate-of relationships.
- Track for physical holdings: edition ID, owning user/library, condition,
  location, acquisition metadata, and availability/lending state.
- Extend ingestion: compute a work key, match an existing work when confidence
  is high, create a new book only when no safe match exists, and attach
  uploads/imports as variants/assets.
- Preserve Calibre and LibraryThing source-aware dedupe.

### Public Interfaces

- Edition list/detail, asset list/detail, physical holding, and variant
  supersession/duplicate APIs for admins/contributors.

### Acceptance Criteria

- Ingestion can match different files to the same canonical work using a work
  key.
- A book detail view shows available digital variants and physical holdings
  according to the viewer's permissions.
- A library admin can mark one variant as superseded or duplicate.
- Calibre re-sync remains idempotent.
- Variant, asset, and holding UI follows the design-system book-detail pattern:
  secure cover, primary action rail, availability summary, and dense
  permission-aware variant tables.

### Tests

Work-key matching, duplicate/supersession, cross-source dedupe,
permission-aware variant visibility, Calibre/LibraryThing regression, and
web/mobile interaction tests for variant selection, supersession, holding
availability, and empty states.

## Phase 9: OPDS, Progress Sync, And Plugin APIs

### Goal

Make Lit Ledger useful to modern ereaders and integrations through stable,
scoped protocols.

### Implementation

- Add a client-neutral progress API for asset-version locators, work-level
  reading status, last-read time, and device metadata.
- Extend library- and capability-scoped integration credentials to
  additional progress clients, with revocation and audit coverage.
- Design Readest and Crosspoint integrations around OPDS for
  discovery/download, the progress-sync endpoint for reading progress, and
  minimal plugin-specific glue.
- Document protocol surfaces in OpenAPI where JSON/HTTP applies, with separate
  protocol docs for OPDS behavior.

### Public Interfaces

- OPDS catalog routes, progress-sync routes, and integration token routes.

### Acceptance Criteria

- Additional clients can resume the correct asset version across devices.
- OPDS never exposes unauthorized or unclean assets.
- Progress updates are user-owned and device-aware.
- Revoking an integration token blocks future plugin access.

### Tests

OPDS XML/feed validation, OPDS authorization, progress conflict/idempotency,
and integration token scope/revocation tests.

## Phase 10: Right-Sized AWS Production Skeleton

C1 moves this phase to `lit-ledger-cloud`; C2 implements it in AWS CDK by
porting signal-fish-cloud's `infra/` app instead of Terraform (ADR 0011).

### Goal

Deploy a low-cost authenticated AWS production bootstrap early enough to
validate real operations without paying for a conventional high-availability
stack before the product needs it.

Primary region is `us-west-1`. The default target is light-use `<$35/month`,
not a guarantee. Current checked estimate is `$34.73/month` before taxes,
domain registration, paid support, free-tier credits, large media growth,
internet egress, CPU-credit overage on burstable T4g resources, and usage above
the documented caps. A strict `<$30/month` profile is experimental until it
passes the same deploy, rollback, light-load, Docker, Caddy, app, agent, and
two-container deployment validation as the default profile.

### Implementation

- Add Terraform under `infra/aws-lowcost` with two steps:
  - bootstrap creates a versioned/SSE-S3 Terraform state bucket/prefix plus a
    DynamoDB `PAY_PER_REQUEST` lock table.
  - main stack uses S3 remote state and the DynamoDB lock for every CI or
    operator apply.
- Use one production environment by default:
  - one public subnet for the EC2 host.
  - two private subnets in different AZs for the RDS DB subnet group.
  - no permanent staging stack.
  - ephemeral restore-drill/test resources must be tagged and auto-destroyed.
- Run the app on one Graviton EC2 `t4g.micro` host with:
  - one Elastic IP / public IPv4 address.
  - 20 GiB gp3 root volume.
  - Docker/Compose or systemd-managed app container.
  - Caddy as the HTTPS reverse proxy and TLS terminator.
  - Let's Encrypt HTTP-01 over ports 80/443.
  - Caddy cert/account state backed up to S3, but safe to regenerate on host
    rebuild.
  - SSM Session Manager for admin shell access; SSH disabled by default or
    restricted to an operator CIDR when explicitly enabled.
- Use managed durable services:
  - private RDS PostgreSQL `db.t4g.micro`, Single-AZ, 20 GiB gp3.
  - RDS is private and not publicly accessible; only the EC2 security group can
    connect to Postgres.
  - one S3 bucket with `media/`, `backup/`, `restore-drills/`, and `deploy/`
    prefixes.
  - S3 uses SSE-S3 by default; RDS storage encryption uses the AWS-managed key
    where supported.
  - EC2 instance role grants least privilege for configured S3 prefixes, ECR
    pull, SSM, CloudWatch logs, and Parameter Store Standard/SecureString
    reads.
  - no AWS access keys live in app config.
- Keep the default exclusions explicit:
  - ALB, ECS/Fargate, NAT Gateway, Multi-AZ RDS, Aurora, CloudFront, WAF, EFS,
    VPC interface endpoints, customer-managed KMS keys, Secrets Manager
    rotation, paid AWS Support, permanent staging, always-on OTEL/Grafana/Loki/
    Tempo/Mimir, Calibre/Ollama production workers, separate worker services,
    public RDS, cross-region replication, snapshot export to S3, EBS fast
    snapshot restore, and provisioned IOPS/throughput above gp3 baselines.
  - Any item in this list is a separate scale-up/HA decision, not part of the
    low-cost bootstrap.
- Track the `us-west-1` bill of materials in `PLAN.md` and update it whenever
  defaults change:

  | Item                                      | Monthly estimate   |
  | ----------------------------------------- | ------------------ |
  | EC2 `t4g.micro`, 730 hours                | `$7.30`            |
  | Public IPv4 / Elastic IP                  | `$3.65`            |
  | EC2 20 GiB gp3 root volume                | `$1.92`            |
  | RDS PostgreSQL `db.t4g.micro`, 730 hours  | `$15.33`           |
  | RDS 20 GiB gp3                            | `$2.76`            |
  | S3 Standard 20 GiB cap                    | `$0.52`            |
  | Route53 hosted zone                       | `$0.50`            |
  | ECR + Terraform state + DynamoDB lock cap | `<= $0.75`         |
  | CloudWatch logs/alarms cap                | `<= $1.50`         |
  | RDS backup overage cap                    | `<= $0.50`         |
  | **Checked estimate**                      | **`$34.73/month`** |

- Keep the strict `<$30/month` profile opt-in:
  - EC2 `t4g.nano`.
  - smaller EC2 root/S3 allocations.
  - tighter CloudWatch/ECR/state caps.
  - promote only after successful runtime validation under the real
    two-container deploy shape.
- Add Postgres production runtime readiness before any AWS deployment claim:
  - `DB_DIALECT=postgres`.
  - `DATABASE_URL`.
  - open through `db.NewDBWithDialect`.
  - run `RunMigrationsWithDialect`.
  - add a one-shot migration command for deploys.
  - app startup may verify migrations but must not be the only production
    migration path.
  - SQLite hot-backup APIs are disabled or replaced under Postgres; operator
    restore uses RDS automated backups/PITR and optional manual logical dumps,
    not SQLite tarball backup.
- Add deploy automation:
  - GitHub Actions builds an immutable image digest and pushes to ECR.
  - GitHub OIDC assumes a deploy role.
  - production Terraform apply uses the remote backend, locking, and a protected
    GitHub Environment/manual approval.
  - deploy concurrency is one-at-a-time.
  - SSM Run Command invokes an idempotent host deploy script.
  - deploy script pulls the image digest, starts the candidate container on
    `127.0.0.1:$candidate_port`, and checks health directly on that port.
  - after candidate health passes, reload Caddy atomically to the candidate
    upstream and run a public HTTPS smoke test.
  - if pre-switch health fails, keep the old upstream; if post-switch smoke
    fails, immediately reload Caddy back to the old upstream.
  - if migrations succeeded but app health fails, roll back app only and rely on
    forward-compatible migration policy.
- Add DB-backed leases/advisory locks so the old and new containers cannot
  double-run side effects during deploy:
  - upload finalization/scanning.
  - metadata extraction.
  - OPDS/feed refresh.
  - failed-upload cleanup.
  - enrichment jobs.
  - backup/restore tasks.
  - source sync.
  - notification fan-out.
  - scheduled maintenance.
- Bound host-local state:
  - no durable app state on host.
  - host-local state is limited to Docker image layers, proxy TLS cache, logs,
    temp files, and optional swap.
  - all host-local state must be bounded and rebuildable from IaC/runbook.
  - no Docker socket, supervisor, bundled Grafana/OTLP, public filesystem
    browser, unauthenticated observability export, or recovery route is exposed
    through the public proxy.
- Add backup/restore and reliability limits:
  - RDS backup/PITR retention is 7 days and RDS backup overage is capped at
    `$0.50` in the low-cost budget.
  - deletion protection is on for the prod DB.
  - final snapshot is required on DB deletion.
  - maintenance window is documented.
  - S3 versioning is enabled.
  - lifecycle aborts multipart uploads after 7 days.
  - temp/quarantine scratch objects expire by product policy.
  - noncurrent S3 versions expire after 30-90 days to stay within the 20 GiB
    low-cost cap.
  - optional `pg_dump` to S3 is manual or ephemeral-drill-only by default.
  - no atomic DB+S3 point-in-time restore is promised; DB recovery uses RDS PITR
    and object recovery uses S3 versioning within their separate retention
    windows.
  - this profile is not high availability; Host, EC2 hardware, or AZ failure is
    rebuild/restore from IaC/runbook and may take hours.
- Add cost and drift guardrails:
  - CloudWatch uses 7-day retention and a `$1.50` cap.
  - no always-on OTEL collector by default.
  - keep standard alarms to instance health, disk, app health, RDS CPU/storage/
    connections, backup failure, and budget.
  - EC2 T4g Unlimited CPU credits and RDS T4g/T3 CPU credits can create overage
    charges above the checked estimate; alarms track EC2 CPU credit usage, EC2
    CPU credit balance, RDS CPU credit usage, and RDS CPU credit balance.
  - create one AWS Budget with `$20`, `$25`, and `$30` alert thresholds.
  - ECR lifecycle keeps the last 5 prod images and deletes untagged images
    after 7 days.
  - CI/IaC guard checks fail if the default stack enables NAT, ALB, Multi-AZ,
    public RDS, provisioned IOPS, unbounded logs, or idle extra EIPs.
- Cite pricing and service constraints in the implementation docs:
  - AWS RDS PostgreSQL pricing, including T4g/T3 CPU-credit overage semantics.
  - AWS EC2, EBS, S3, VPC public IPv4, Route53, ECR, SSM, Budgets, and
    CloudWatch pricing, including EC2 T4g Unlimited CPU-credit semantics.
  - AWS Price List Bulk API data used for exact `us-west-1` instance/storage
    rates.
  - RDS DB subnet group/VPC documentation.

### Public Interfaces

- Production configuration for DB, storage, OIDC, sessions, allowed origins,
  proxy trust, secrets, observability, and AWS region.
- New runtime DB config:
  - `DB_DIALECT=postgres`.
  - `DATABASE_URL`.
- New deployment/IaC surface:
  - `infra/aws-lowcost`.
  - SSM deploy command.
  - ECR image digest input.
  - Caddy upstream switch configuration.

### Acceptance Criteria

- `us-west-1` low-cost Terraform plan creates only the default bootstrap
  services and passes the cost-contract guard.
- Authenticated health/smoke test passes behind Caddy/TLS.
- Candidate-container health passes before Caddy switches traffic.
- Failed deploy rolls back within 5 minutes of a failed health check when the
  old container is still compatible with the migrated schema.
- Restore drill can recover DB and assets into an ephemeral tagged test
  environment without leaving always-on resources.
- Replacing the app host preserves books, memberships, upload sessions, assets,
  scans, backup history, and object bytes through RDS/S3 only.
- AWS production config fails closed if media, backups, upload sessions, scan
  state, or asset metadata point at host-local durable storage.
- Public deployment exposes no filesystem browser, observability export,
  backup, source config, recovery, or admin surface without proper authz.
- Budget/drift checks reject NAT, ALB, Multi-AZ RDS, public RDS, unbounded
  CloudWatch retention, and extra idle public IPv4 addresses in the default
  low-cost profile.

### Tests

- `PLAN.md` low-cost AWS cost-contract test.
- IaC validation and drift/cost guard tests.
- Postgres runtime smoke test using `DB_DIALECT=postgres` and `DATABASE_URL`.
- Migration command smoke test.
- Migration compatibility tests.
- Candidate-container deploy smoke test.
- Caddy switch and rollback tests.
- DB-backed job lease tests proving old/new containers do not double-run side
  effects.
- Restore drill tests with auto-destroyed ephemeral resources.
- Stateless host replacement test proving RDS/S3 durability.
- Production config validation tests for RDS/S3 required settings and local
  durable storage rejection.
- Trusted proxy/TLS/header tests behind Caddy.

## Phase 11: Mobile App V1

### Goal

Ship a useful Expo mobile app from the monorepo that validates the north-star
client experience.

### Implementation

- Build `apps/mobile` with Expo Router, React Query, the generated client from
  `packages/api-client`, shared types from `packages/domain`, shared
  design-system tokens and mobile component patterns, secure token storage, and
  push notification support.
- V1 flows: configure server URL (checked through `GET /api/server-info`), redeem invite, OIDC login using native auth
  with PKCE, browse authorized libraries and collections, search the catalog,
  view book details and available variants/assets, download/open clean
  authorized files in external reader apps, update reading status/progress,
  view notifications/activity, and edit profile/preferences.
- V1.5 flows: barcode/ISBN scan, upload personal files, recommendation
  browsing, offline metadata cache, and queued offline progress updates.
- Add deep links for invite redemption, the auth callback if needed, book
  detail, and notification targets.
- Add EAS preview builds in CI after the app skeleton is stable.

### Public Interfaces

- Mobile consumes only OpenAPI/generated-client surfaces where possible.
  Mobile-specific endpoints must be added to OpenAPI before use.

### Acceptance Criteria

- A user can install a preview build, connect to a self-hosted server, sign in,
  browse an authorized library, open a book detail, and update progress.
- Mobile cannot access unauthorized libraries or unclean assets.
- Expired/revoked sessions fail cleanly and return the user to login.
- Push device registration is user-owned and revocable.
- Mobile screens visually match the web design paradigm: warm/paper/dusk token
  family, dense catalog/detail patterns, accessible touch targets, and the same
  status/empty/error semantics.

### Tests

Per the mobile matrix in
[.llm/skills/platform-test-matrix.md](./.llm/skills/platform-test-matrix.md),
plus a generated-client compile test and mobile visual smoke screenshots for
auth, catalog, detail, shelf/progress, loans, notifications, and settings.

## Phase 12: Public Release And App Store Readiness

### Goal

Make the platform and mobile apps safe to publish and operate.

### Implementation

- Add app-store materials: app name, icon/splash, screenshots, support URL,
  privacy policy, account deletion URL/process, and app review notes.
- Use store-safe language: "connect to your self-hosted Lit Ledger server,"
  "manage and read from libraries you control," "open-protocol library client."
  Avoid "share our library with friends" as a public value prop.
- Add compliance workflows: account deletion, data export, an abuse/reporting
  posture if user-generated uploads are exposed, and operator-controlled
  sharing policy.
- Add release gates: HTTPS production server, auth/session revocation, private
  data deletion, upload safety, no public unauthenticated media access, and an
  app privacy manifest where required.
- Add EAS Submit only after release gates are satisfied.
- Point app review notes at the reviewer-only `demo` library on
  `library.litledger.io` (ADR 0011).

### Acceptance Criteria

- The app can be submitted with accurate privacy details.
- A user can delete/export their account data.
- Store copy does not imply unauthorized content distribution.
- Public API surfaces are versioned and documented.

### Tests

Account deletion, privacy/export, a release checklist CI gate, and an app
build/submission dry run.

## Open Cross-Cutting Work

Standing invariants live in
[.llm/skills/platform-invariants.md](./.llm/skills/platform-invariants.md).
Only unresolved items are tracked here.

- [ ] AWS production must avoid Docker socket control from the app.
- [ ] Calibre/Ollama auto-hosting remains local/dev until explicitly redesigned
      as separate production workers/services.

## End-State Acceptance Criteria

- An instance admin can deploy Lit Ledger to AWS through CI/CD with TLS,
  Postgres, S3, secrets, monitoring, backup, and rollback.
- An admin can invite a trusted user to a library with a scoped role.
- The invited user can sign in through OIDC from web or mobile.
- The user can browse/search only authorized libraries.
- The user can download/open only clean authorized assets.
- The user can maintain private reading progress, ratings, reviews, and
  recommendations.
- A contributor can upload personal library files; files remain invisible until
  clean processing completes.
- Multiple variants of the same work can coexist without duplicating the
  canonical book unnecessarily.
- OPDS and progress-sync integrations work with scoped revocable tokens.
- Web and mobile clients share generated API contracts from the monorepo.
- Public app-store language and compliance workflows are ready for review.
