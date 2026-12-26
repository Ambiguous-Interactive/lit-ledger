# Changelog

<!-- markdownlint-disable MD024 -->

All notable changes to this project are documented in this file.

The format is based on Keep a Changelog and this project adheres to Semantic Versioning.

## [Unreleased]

### Changed

- The second Calibre sync now owns the remaining metadata fields, not just titles. Every mapped book records the source values Calibre showed at import (authors, rating, description, language, publisher, series and series position — SQLite migration 073; Postgres migration 078), and each re-sync refreshes the fields a curator never touched in Lit Ledger, keeps what the curator edited while Calibre stayed unchanged, and records a per-field conflict (the source value next to the catalog value) when both sides changed — the same decision the title machinery has always made, now per field, written in one serializable transaction with the title and asset refresh. Conflicts surface in the sync history (`fieldConflicts` on every log) and on the Calibre library settings page next to the title conflicts, so a librarian can trust that a second sync either applied Calibre's edit or told them why it didn't. Mapped books imported before this change adopt their current values as the baseline on the first re-sync and report the drifted ones; tags join the same ownership contract — the compared value is the sorted set of tag names, the import seeds the tag baseline, a curator-untouched set follows Calibre in the same transaction, a curator-only edit keeps the curated links, both-sides edits record the `tags` conflict, and a sync whose source tag read failed skips tag ownership instead of treating every tag as removed. Local Calibre edit flows are unchanged.

- OPDS catalogs search curated descriptions as well as titles and authors. The acquisition feed's `q` matches literal text within a copy's curated description (any ASCII case, punctuation included) in addition to titles and author-role names, so a device search for words the catalog's description records — the metadata Calibre sync and enrichment curate — finds the copy even when the title and author spellings differ from what the reader remembers. `docs/opds.md` documents the search behavior.

- The second Calibre sync now owns tags, closing the field-ownership deferral. The compared value is the sorted set of tag names (the authors' link-model diff contract): the import seeds the tag baseline alongside the other fields, a curator-untouched set follows Calibre's edits in the same serializable transaction, a curator-only edit keeps the curated links, both-sides edits record the per-field `tags` conflict on the sync log and the library settings page (labeled "Tags"), a sync whose source tag read failed skips tag ownership for that run instead of treating every tag as removed, and the baseline representation keeps the same distinction — a failed read serializes no `tags` key (never observed) while an observed empty set stores `[]` — so a recovery path that seeds a baseline mid-failure cannot authorize overwriting a curator's removal on the next sync.

- OPDS cover revalidation no longer reads the stored EPUB. The server now records a SHA-256 digest of the exact JPEG bytes it serves for a copy — written at publication for an embedded cover, at cover generation for a drawn one, and after the first full cover read for rows older binaries wrote — and answers a matching `If-None-Match` for `/opds/epubs/{id}/cover` from that one indexed row, skipping the storage open and JPEG re-encode every earlier revalidation paid (`Cache-Control`, ETag format, HEAD behavior, and the served bytes themselves are unchanged; SQLite migration 072 and Postgres migration 077 add the nullable `storage_assets.epub_cover_sha256` column, which old binaries keep working without). A device that revalidates its cover grid on every catalog refresh — the common KOReader flow — now costs the server one indexed row read instead of a full EPUB read and decode, which on object-storage deployments is the difference between a billed read and none. `docs/opds.md` documents the fast path.

- The supervised and standalone Ollama dependency images update to 0.40.25, and the bundled observability image (grafana/otel-lgtm) updates to 0.44.0, keeping the compose, supervisor defaults, and baked image ENV in lockstep.

- The supervised and standalone Ollama dependency images update to 0.40.25, and the bundled observability image (grafana/otel-lgtm) updates to 0.44.0, keeping the compose, supervisor defaults, and baked image ENV in lockstep.

- OPDS catalogs search authors as well as titles, describe each copy, revalidate cheaply, and timestamp the whole catalog. The acquisition feed's `q` matches literal text within author-role names (displayed or sort spelling, any ASCII case) in addition to titles, so a device search for an author finds the copies the catalog lists them under; editors and other roles never match. Each acquisition entry carries the book's curated description as its Atom `content` when one exists. The feed's `updated` timestamp is now the newest publication or book edit across the whole filtered catalog or collection — window maxima computed independently of pagination — instead of the newest copy on the returned page, so a copy landing on a later page still bumps it, an out-of-range page still carries it, and a curator's title or description edit moves it without a new publication; the navigation feed's timestamp covers the newest collection edit the same way. A scope that emptied (every matching copy unpublished) keeps the epoch placeholder in `updated` and sends no `Last-Modified`, because removals cannot advance a maximum — date-based revalidation can no longer answer 304 for content that was just removed. Feeds, covers, and the OpenSearch description send a strong `ETag` derived from their exact bytes and honor `If-None-Match` with `304 Not Modified` (the feeds also carry `Last-Modified` and therefore honor `If-Modified-Since`), under `Cache-Control: private, no-cache` so a private client may store but must revalidate before each use — repeated catalog and cover fetches from reading devices no longer re-transfer every byte to the device, cutting the repeat-fetch bandwidth that dominates on object-storage deployments (the server still authenticates every request and reads the stored copy to compute the validator, and covers still cost their storage read). Downloads stay uncacheable (`private, no-store`). `docs/opds.md` documents the search, timestamp and caching behavior.

- The LLM agent skills tree now follows the agentskills.io directory standard: every skill lives at `.llm/skills/<name>/SKILL.md` with validating frontmatter (`name` matching its directory, a keyword-rich description, and `metadata.trigger`/`metadata.category`), the 43 skills that exceeded the new 150-line hard limit are split into parent and child skills with no content lost, the generated index, size lint (150/150-hard/140-critical/120-warning for skills; the 300-line bands still govern `.llm/context.md`), instructions lint, and the pre-commit and Claude post-tool-use hooks all understand the new layout, and the repository's scripts, docs, comments, and contract tests reference the new paths.

### Added

- AWS access now uses temporary SSO credentials end to end — no static keys. The devcontainer gains a checksum-pinned AWS CLI v2 installer (`.devcontainer/install-aws-cli.sh`, 2.44.8) so `aws sso login` works in the container, mounts `~/.aws` on a persistent named volume (`lit-ledger-aws-config`, 0700, created by the image) so `aws configure sso` profile definitions and the SSO token cache survive container rebuilds, and ships `npm run aws:login` / `npm run aws:identity` (`scripts/aws-login.sh`): the wrapper loads the allowlisted `.env.local` names through the MCP env exporter, forces the device-code login flow (`--use-device-code` — the default authorization-code flow needs a loopback callback no external browser can complete), selects the login via `AWS_SSO_SESSION` (optional `[sso-session]` block) or `AWS_PROFILE`, and verifies the resulting identity with `sts get-caller-identity` through `AWS_PROFILE` — required, because an sso session stores only the login token while the profile names the account and role the `aws_iac`/`aws_pricing` MCP servers actually receive (only the account id and ARN are printed, never credentials). A token expiry is repaired by re-running `aws:login`. `scripts/aws-login.test.sh` covers the selection semantics (session-only logs in but refuses the identity check naming `AWS_PROFILE`, session-over-profile login precedence, `--check` without login, the missing-CLI hint on an isolated PATH) against a fake `aws` binary, and the AWS CLI pin joins the offline installer-lockstep contract and the nightly registry-freshness check. The one-time profile creation gets the same treatment: `npm run aws:setup` (`aws-login.sh setup`) drives `aws configure sso --use-device-code` — the PKCE authorization default since CLI 2.22 needs a local browser, which a container does not have — names the profile from `AWS_PROFILE`, then verifies the fresh identity, and is contract-pinned alongside the login flow.

- The devcontainer now hydrates a managed MCP (Model Context Protocol) server layer into the three agent harnesses on every container start: Codex (`.codex/config.toml`, marker-bounded managed blocks), Claude Code (`.mcp.json`) and OpenCode (`opencode.json`) are regenerated from a single catalog (`scripts/mcp/servers.mjs`) by `scripts/mcp-hydrate.sh` (also `npm run mcp:configure`), covering the GitHub native server (existing, now managed), `git` (`uvx mcp-server-git`), headless Playwright (`@playwright/mcp`), Z.AI vision (`@z_ai/mcp-server`, `Z_AI_MODE=ZAI`), and the AWS documentation/pricing/IaC servers (`uvx awslabs.*`). Credentials travel by env-var name only in every dialect — Codex `env_vars` passthrough, Claude `${VAR}`/`${VAR:-default}` expansion, OpenCode `{env:VAR}` substitution — so no secret value ever reaches a tracked file; a managed `~/.bashrc` hook installed by the hydrator selectively exports the allowlisted `.env.local` names into interactive shells (never sourcing the file, never printing values), a tracked `.env.example` documents every name with placeholders only, `npm run check:mcp-secrets` checks every parsed `.env.local` value of at least 12 characters against tracked text files (printing variable names and file paths only, xtrace disabled, and failing loudly if the git scan itself cannot complete), machine-local opt-outs are selector env vars (`GITHUB_MCP_SERVERS`/`DEV_MCP_SERVERS`/`ZAI_MCP_SERVERS`/`AWS_MCP_SERVERS`, `all` by default, honored by the hydrator and `npm run mcp:configure`, while `check:mcp-config` always compares against the selector-free default so the gate cannot report phantom drift), `npm run mcp:list`/`mcp:probe`/`check:mcp-config` inspect the result offline, and `npm run check:mcp-versions` compares `scripts/mcp/versions.json` pins against the live npm/PyPI/GitHub registries (failing on lookups it could not complete) plus the devcontainer installers' hard pins — a new offline contract test enforces that lockstep, the devcontainer gains a checksum-pinned `uv` installer (`.devcontainer/install-uv.sh`) for the Python-based servers, and the usage contract lives in `.llm/skills/mcp-servers/SKILL.md`.

- Members can now report content and people to their library admins, and admins can review and dismiss the reports. `POST /api/books/{id}/report` lets any active member of the book's library flag a book, `POST /api/library-memberships/report` flags a fellow member of a library (a missing library, or a target without an active membership in it, answers 404 so membership state is never revealed), `GET /api/reports?libraryId=` paginates the library's OPEN report queue with the reported book's title and reported user's display name joined in, and `POST /api/reports/{id}/dismiss` closes a report with an optional note — the queue and both admin surfaces are library-admin scoped (instance admins see every library; a report in a library the caller cannot administer answers 404, indistinguishable from a missing id). Reports live in a new `content_reports` table (SQLite migration 071; Postgres migration 076) whose CHECK constraints bound the free-text reason to 1–2000 characters, require exactly one subject (a book or a member, never neither or both), and pin the open/dismissed status; dismissal rewrites only the dismissal fields, so the original report is preserved for the audit trail, and the dismissal update is conditional on the row still being open — a second admin who arrives after a dismissal observes the first admin's actor and note instead of overwriting them, and only that real transition writes the dismissed audit row (a losing racing dismissal and a re-dismiss are recorded as no-ops) — and `content_report_created`/`content_report_dismissed` audit rows record both actions with the report's library and id. All four operations are documented in `docs/openapi.yaml`, the generated client exposes `createBookReport`, `createMemberReport`, `listReports` and `dismissReport`, and every write is covered by repository contract, service, and API tests on both dialects. The web app ships both ends of the flow: a `settings/reports` admin page (sidebar entry `Reports`) lists the library's open queue with pagination and a per-report Dismiss dialog carrying the optional note behind the same library-admin gating as Memberships (switching libraries never shows the previous library's rows, dismissing the last row of a full last page steps back a page, and the dialog cannot be closed mid-dismissal), whose member table also gains a per-member "Report to library admins" action with the same reason prompt; the official mobile app's book detail screen gains a "Report to library admin" control after the reading-progress control — an inline reason panel whose send press is held disabled while the request is in flight, confirms with a sent note on success, clears a failed attempt's error as soon as the reason is edited or the panel reopens, and maps the server's 403/400 refusals to friendly copy for a retry, and the member-report flow fails closed when the membership wiring is absent (even for an instance admin, whose target-membership lookup would otherwise dereference it) and never lets an older in-flight submission clear a newer member's report draft.

- OPDS catalog entries now name each copy's authors. The acquisition feed's Atom `author` elements carry the book's author-role names in the library's author order (sort name, then author ID), filled in one batched query per catalog page — with the page's book IDs deduplicated before batching, so one book backing many published copies still lists its authors exactly once even when the copies straddle query batches — keeping pagination, title search, collection views and both sorts byte-stable. Books without author records list none, and editor/illustrator/translator credits stay out of the reader catalog. Reading devices such as KOReader render the author line under each title instead of a bare edition string; the catalog, collection and search views share the same metadata, and `docs/opds.md` documents the entry shape.

- Two more workflow install steps run from tested repo scripts instead of inline CI YAML: the SHA-pinned govulncheck install (the pin must be the 40-hex immutable commit SHA — tags and versions are refused — with a cache short-circuit and a post-install PATH guard) is `scripts/install-govulncheck.sh`, and the dev-reliability shellcheck install (idempotent apt path with a post-install verification) is `scripts/install-shellcheck.sh`. Both have behavioral test suites registered in `make test-scripts-shell` and run in the Dev Script Reliability CI job; the workflow steps call them via the `ensure-go-lint-tool.sh`-style argv-pin convention and the workflow contracts and cache-pin guards moved in lockstep.

- Three more workflow steps run from tested repo scripts instead of inline CI YAML: the Android preview APK build (timing, APK placement, step-summary telemetry, disk reclaim) is `scripts/build-mobile-preview-apk.sh`, the pinned Maestro install (fail-closed SHA-256 verification) is `scripts/install-maestro.sh`, and the release image preparation (syft presence, lowercased registry image output) is `scripts/prepare-release.sh`. All three have behavioral test suites registered in `make test-scripts-shell` and run in the Dev Script Reliability CI job; the workflow steps now call them with their inputs traveling through env vars.

- Upload staging-lock diagnostics can be turned on per server: setting `LIT_LEDGER_UPLOAD_LOCK_TRACE=1` makes the local upload intake trace every staging-lock lifecycle operation — the `.upload-locks` directory creation, the registry and lock-file opens, the removals, and the re-establish-and-retry repairs when the directory vanishes mid-acquire — with the storage root and lock paths on stderr. The trace exists so a vanished `.upload-locks` directory or a stale root view on a shared root (the macOS staging flake class) can be diagnosed from a running server's output instead of only from a failing test, and it stays silent by default.

- The license gate now also judges the native dependencies the official mobile apps link at build time. A new `ios` artifact collects every podspec inside the npm packages Expo autolinking resolves for the mobile app — the closure `expo prebuild` links — reading each pod's own license declaration first and the sibling package.json license field when the podspec defers to it, and a new `android` artifact parses the Gradle `releaseRuntimeClasspath` dependency report the Android preview build now generates, resolving each coordinate's license from its POM on Google Maven or Maven Central. Both flow through the same allowlist, exceptions and stale-exception rules as the Go and npm artifacts, so a GPL pod or Gradle dependency turns the gate red, and coordinates whose license cannot be resolved report as unresolved instead of being judged silently. The `License Check` job collects the ios artifact on every pull request; the Android preview build runs the full gate against its own dependency report.

- Pull requests are now checked for DCO sign-offs. The new `DCO Sign-Off` CI job fails `CI Success` when a pull request commit's final trailer block carries no `Signed-off-by:` trailer matching its author name and email exactly, which `CONTRIBUTING.md` has always asked for (`git commit -s`) without any enforcement. The job judges every commit with the checker extracted from the event's base revision, so the code that judges a pull request never comes from that pull request; while the checker itself is landing (a base revision that predates it), the pull request's own copy runs the same policy over its commits without any credential in its environment, and the job says so with a warning line. Commits authored by GitHub bots are exempt because a bot cannot certify the Developer Certificate of Origin, so automated dependency pull requests keep passing — the exemption follows GitHub's verified bot identity for the commit, not the commit-controlled author email, and the gate refuses a verdict (exit 2) when the commits API returns fewer commits than the pull request reports, since its results are capped and an incomplete list must fail rather than pass. On events without a pull request (pushes and merge groups) the job reports a documented no-op pass, since squash merges and merge-queue commits are GitHub-authored and their source commits were already checked while the pull request was open.

- Release Docker images now report their release tag in `GET /api/server-info` instead of `dev`. The release workflow passes the pushed tag into the image build as a `LIT_LEDGER_VERSION` build argument and `docker/Dockerfile` links it into the server binary, so the compose path most self-hosters use reads the running release from the discovery endpoint — previously only GoReleaser archives, built from the tagged checkout, reported the tag, while Docker images reported `dev` because their build carries no version control information. A contract test pins the `-X` link symbol against the package, the ARG declaration and the workflow wiring, because the linker ignores an unknown `-X` symbol silently. Compatibility still runs on `apiVersion`, so this is informational; the GoReleaser/VCS-stamped behavior and the `dev` fallback for builds without version information are unchanged.

- Cover art now works on S3 deployments. The cover queues drop their `provider = 'local'` filter — embedded-cover indexing and generated fallback covers run for published copies on every provider — and the `storage_assets` partial indexes rebuild without the predicate (SQLite migration 070; Postgres migration 075, which also widens to the `unscanned` verdict the SQLite indexes already carry). Generated covers live behind a new `GeneratedCoverStore` capability the router wires onto the configured provider: the S3 adapter writes the derived JPEG through a normal Put, downloads it to task-local scratch for readers, and serializes writers per cover through S3 conditional writes — a claim is an `If-None-Match: *` create that the first contender wins, a stale holder is taken over by an `If-Match` overwrite of exactly the observed version so two contenders racing the same takeover cannot both succeed, and a release re-reads its holder token and overwrites the observed version with a released marker, so a broken holder can never remove a successor's hold and the lock lifecycle deletes nothing (the marker persists per derived cover the way the local provider's lock files persist). The MinIO-backed storage contract proves the cover round trip (write → read byte-identical, regenerate replaces, removal → not found) and the lock contract (one holder excludes contenders, a stale holder is taken over, a concurrent takeover admits exactly one contender, a broken holder's release leaves the successor's hold intact), a constructor contract pins that a nil local provider or a failed local-root configuration disables the intake instead of boxing a typed-nil provider into a role interface, and a service-level contract pins that generation, reads and orphan cleanup all flow through the configured cover store — never the host's local paths. KOReader indexing/verify and OPDS cover/download already read through the provider boundary and are unchanged; local-storage servers are unchanged.

- A server deployed on S3 now accepts private EPUB uploads end to end. The intake names its storage roles on the provider boundary: reserved uploads keep landing as host-local ephemeral scratch (the default `DATA_DIR/media` root, non-durable by design) while the published copies are written through the configured provider — local media on a single-host server, the S3 bucket under `STORAGE_S3_PREFIX` with SSE-S3 (or SSE-KMS) on a deployed server — and downloads, KOReader progress resolution, and cleanup read and delete through the same store, so `GET /api/server-info` now reports the `uploads` capability for S3 deployments too. The publication ledger records the configured provider per copy in `storage_assets.provider` — SQLite migration 069 rebuilds the table in place to widen the CHECK (the provider-filtered partial indexes keep their `local` predicates until cover indexing follows), Postgres migrations 073/074 add the widened constraint `NOT VALID` and validate it in its own committed transaction so the validation scan never blocks writers — and the MinIO-backed storage contract now proves a published EPUB comes back byte-identical through the S3 store, alongside the existing provider contract suite. Generated covers keep their local namespace until the cover paths follow the asset store onto the provider boundary; local-storage servers are unchanged.

- A server running without a malware scanner can now publish private EPUB uploads. Validation recorded format-clean uploads with an empty `scanStatus` that no worker would ever advance (the scan worker only exists when `STORAGE_CLAMD_SOCKET` is configured), so edition review answered 409 forever and no book could ever reach the reader. A validated upload on a scannerless server now records the explicit `unscanned` verdict inside the validation transaction — audited as `upload.scan_unscanned` — review and publication accept it alongside `clean`, the web upload dialog treats `unscanned` like `clean` for edition review and publication, the published asset keeps the same honest state through listing, download, KOReader progress resolution and cover indexing, and the OpenAPI `scanStatus` enum documents the new value. Servers with a configured scanner are unchanged: the worker still owns the verdict and an empty status keeps waiting for it. The SQLite migration rebuilds `upload_sessions` and `storage_assets` to widen the inline CHECK constraints (the cover-sweep partial indexes widen with them); Postgres widens the same two constraints in place with `NOT VALID` + `VALIDATE` so the validation scan never blocks writers.

- The official app has a settings screen: the signed-in profile, "Export my data" — which downloads the caller's profile export (profile, ratings, reviews, reading status, progress) into a JSON file and hands it to the system share sheet — account deletion behind an explicit two-press confirmation that says what is erased and surfaces the server's last-active-admin refusal, sign out, and switching or removing the saved server. The app now remembers the last three servers it signed in to: the sign-in screen seeds its server field from that list and offers saved-server chips, "Switch server" ends the session while keeping the list so another saved server can be picked, and "Remove saved server" ends the session and drops that server from the list. The server endpoints behind the flows — `/api/profile/export` and `/api/profile/delete` — already existed and stay unchanged; the end-to-end smoke journey now exports and deletes a second family member's account, proves the deleted session stops authenticating while the surviving member's keeps working, and the Mobile E2E emulator lane captures the settings, export and delete-confirmation screens.

- The server has an explicit deployment mode. Set `DEPLOYMENT_ENV=production` to declare the managed deployment, where hosts are disposable and durable data lives only in Postgres and S3: boot then fails closed unless the database runs on Postgres (the SQLite file, its backup archives, upload scan state, and asset metadata are durable host-local storage a replacement host discards) and media and upload-session bytes live on S3, with the existing `STORAGE_ALLOW_LOCAL_IN_PRODUCTION=true` as the explicit durable-disk escape hatch. The mode arms the storage guard too, so `STORAGE_PRODUCTION=false` cannot weaken it, and self-hosted single-node installs keep every default by leaving the variable unset.

- Background jobs coordinate through DB-backed exclusive leases (new `job_leases` table on both dialects): during a rolling deploy the old and the new container both run their tickers, and the lease is what stops the same enrichment job, Calibre sync or backup schedule, source-connector sync, identity-cleanup sweep, or upload validation/scan/index pass from running twice. A holder releases on graceful stop, renews from the moment it acquires (so setup work cannot outlive the lease), keeps renewing through an API-cancellation drain, and renews for the whole pass on the cleanup sweeps, upload workers, and enrichment startup repair (whose lengths have no fixed ceiling), so a crashed holder's lease is stolen by the TTL instead of blocking the queue. A lost lease stops the work at its next context boundary and writes nothing of the successor's state — an interrupted enrichment book stays pending for the new holder whatever the interrupted apply reported, and the completion write only happens after a fresh ownership renewal — while startup repair retries while a peer holds the worker lease instead of being skipped. Every renewal call is bounded (with a one-second floor so slow storage cannot read as a loss), a SQLite acquire or renewal whose write outlived the stored TTL reports loss and re-extends from the current clock instead of claiming a stale lease, expiry is judged in-statement by the database's own clock on both dialects (Postgres clock_timestamp(), SQLite julianday('now')) so a busy-waited write grants the full TTL from commit, positive TTLs round up to whole milliseconds without overflow, and host clock skew cannot steal a live lease, and a two-process contract test against one database proves held intervals never overlap.

- `GET /api/health` is now a real readiness probe: it answers 200 only while the database answers a bounded read on the reader pool (SQLite WAL readers keep answering while a long backup holds the write lock) and 503 with the same envelope otherwise, so the launchers, container healthchecks, and the deploy pipeline's candidate-container health gate poll actual readiness instead of a static ok. The route ships its 503 documented in `docs/openapi.yaml`.

- The official app's book detail shows reading progress: the recorded fraction through the work, the reporting device, and a Clear affordance, sourced from the caller's per-book position and held disabled while a clear is in flight. The session-authenticated, client-neutral progress API behind it — `GET`, `PUT` and `DELETE /api/books/{id}/progress` — is documented in `docs/openapi.yaml`, and the generated client exposes `getReadingProgress`, `setReadingProgress` and `deleteReadingProgress`. A progress update carries a required `percentage` (0–1), an optional 36-character `assetId` naming the published EPUB version, an optional private `locator`, and optional `device`/`deviceId` labels that default to `unknown`; text limits count characters like the database checks do and refuse embedded NULs that PostgreSQL could not store, writes are last-write-wins with `updatedAt` as the last-read time, and the first update for a book records the work-level `reading` status without ever overwriting a status the reader already chose (the same rule the KOReader device protocol follows, now one shared write path). Clearing progress treats an already-cleared position as done, and account erasure hard-deletes the reader's progress rows alongside the rest of their data.

- The mobile app's book detail screen tracks reading status: four choices — Want to read, Reading, Read, Abandoned — plus a Clear affordance that shows only while a status is recorded, backed by the caller's per-book reading status, with the row held disabled while a change is in flight so a double press cannot interleave two writes. `GET`, `PUT` and `DELETE /api/books/{id}/reading-status` are documented in `docs/openapi.yaml` (the undocumented-route allowlist shrank 190 → 187), and the generated client exposes `getReadingStatus`, `setReadingStatus` and `deleteReadingStatus`. Storing a reading status now keeps the timestamps it already recorded: re-entering `reading` no longer resets `startedAt`, and switching between `read` and `abandoned` no longer resets `finishedAt` — the stamps only fill values that are missing.

- The official app opens invitation links: `litledger://invite/<token>` lands on a redemption screen where the invitee confirms the family server — carried on the link as `?server=` or entered in place — and one press redeems the code into a signed-in session. Expired, revoked, already-used, email-mismatched and sign-on-only codes state why the library cannot be joined, with the same answers as the web invite page, and the one-use code is only spent on an explicit press after a saved session has finished validating, so a pending restore cannot overwrite the redeemed session. If secure storage rejects the redeemed session, it still applies for the running session instead of being lost with the spent code. A cold start that races the OS link delivery arrives without a code and asks for a fresh link instead of guessing.

- The open-source cutover is scripted end to end: `scripts/cutover/publish-public-repo.sh` runs the whole split from the merged `main` — it builds the verified public export with its gate suite first, renames this repository to the read-only `lit-ledger-archive`, creates the public repo with its description, `https://litledger.io` homepage, topics and squash-only merges, turns on private vulnerability reporting and verifies it before anything is pushed, enables secret scanning, push protection, Dependabot alerts and security updates with read-backs, replicates the live branch rulesets and applies the committed one from inside the export, pushes only the export's single fresh commit, waits for `CI Success` on that first commit, creates the private `lit-ledger-cloud` as the transfer destination, persists the open-issue snapshot before the first transfer, moves every open issue (the C-track cloud set to the cloud repo, the rest to the public repo) and records the old-to-new number map (resume runs merge with the recorded map and the persisted snapshot), archives the old repository, and repoints the local checkout. It is dry-run by default (no GitHub calls at all), idempotent — every phase re-reads live state, skips completed work, and refuses to continue when a verification fails — and resumes through the renamed repository. CI's changelog and PLAN.md lanes select the public-export context through `scripts/ci-select-export-context.sh` only when the tracked `.public-export.json` provenance file is present AND the repository's root commit is the fresh export commit — a decision no pull request can forge by adding the file — so the same workflows pass in both the source repository and the fresh public one while the export-only exceptions stay out of reach there.

- The mobile app's catalog rows open a book detail screen: the cover placeholder, the book's metadata with its resolved publisher and series, and the clean published EPUB files the server lists for it. "Open in reader" streams the file with the session's bearer token, shows download progress, and hands the saved EPUB to the system share or open sheet, where an external reader picks it up; an asset outside the caller's scope answers the server's 404 and the screen says so instead of offering the file. `GET /api/books/{id}` is documented in `docs/openapi.yaml` (the undocumented-route allowlist shrank 191 → 190), the generated client exposes `getBook`, and the client generator now supports path parameters. The Mobile E2E compose stack gains a clean-verdict clamd stand-in (`cmd/clamd-clean`) so the background scan worker can clear the staged EPUB the spec publishes for the captures.

- A stock server now accepts the official mobile apps' sign-in. When `OIDC_NATIVE_REDIRECT_URLS` is unset, the server allows the official app's `litledger:///auth/callback` redirect alongside the configured OIDC settings, so a self-hoster who sets nothing can sign in from the app. Setting the variable replaces the default, and an explicit empty value disables native app sign-in. The default never enables OIDC by itself: `GET /api/server-info` still reports `nativeRedirect: false` until a provider is configured. The README documents the default and why an intercepted custom-scheme redirect cannot produce a session.

- The mobile app's signed-in screen is now a catalog: a library switcher over the principal's visible libraries, the paginated book list, and full-text search. The list and search accept an optional `libraryId` scope; naming a library without an active membership answers 403, and the app falls back to every visible library with a notice. The default-library scope also includes books that still carry the legacy zero library id, matching the other library-scoped queries. `GET /api/books` and `GET /api/search` are documented in `docs/openapi.yaml`, and the generated client exposes `listBooks` and `searchBooks`.

- The storage layer's S3 backend is implemented on the approved AWS SDK for Go v2 behind the existing `STORAGE_*` environment contract. `STORAGE_PROVIDER=s3` now constructs a provider that stores every key under the configured `STORAGE_S3_PREFIX`, writes objects with server-side encryption (SSE-S3, or SSE-KMS when `STORAGE_S3_KMS_KEY_ID` is set), reads credentials only through the AWS SDK default chain, serves range windows capped at the object end exactly like the local provider (a start past the end, or a negative offset, is `ErrInvalidRange`), and offers multipart uploads with presigned part URLs and presigned downloads. CI runs the shared storage provider contract suite against MinIO backed by KES. The EPUB upload intake keeps staging locally until it moves onto the provider boundary.

- The Postgres CI smoke drives the private EPUB intake end to end: it reserves a session, stages the file, waits for the malware scan and validation workers, publishes the copy onto a book, and then syncs KOReader reading progress for it with the invited member's credential. Two `migrate` runs against the same fresh Postgres database at once, as overlapping deploys do, are part of the smoke.

- The Android app's release build can sign in to a server at `http://localhost` or `http://127.0.0.1`, as the app's server check already allowed. Every other server still needs HTTPS. Sign-in on Android no longer completes twice when the browser hands the app its redirect, and no longer fails when Android reports the browser closed before the redirect arrives. The `Mobile E2E` workflow installs an x86_64 preview APK on an Android emulator and signs it in to the test OIDC stack with Maestro.

- Contributors can test single sign-on end to end without a real identity provider. `docker compose -f docker/docker-compose.oidc-test.yml up --build --wait` starts the server image with a test OIDC issuer that signs in one fixed user after a button press, and allows the mobile app's `litledger:///auth/callback` redirect. `npm run test:e2e:compose --workspace web` then redeems an OIDC invitation in Chromium and completes the sign-in the app performs. The issuer signs anyone in, so the stack binds to loopback and is for test machines only.

- The mobile app checks a server with `GET /api/server-info` before sign-in. It says so when the address is not a Lit Ledger server, when the server needs a newer app, when the server runs a release the app no longer supports, or when the server does not allow sign-in from the app. When the server rejects the session with a 401, the app clears it and returns to sign-in. `apps/mobile/eas.json` defines `development`, `preview` and `production` build profiles.

- The server can run on Postgres. Set `DB_DIALECT=postgres` and `DATABASE_URL`, and run `lit-ledger migrate` to apply migrations before a deploy. A connection string that sets `options` or `search_path`, or a `DATABASE_URL` without `DB_DIALECT=postgres`, stops startup with an error. On Postgres, `POST /api/backups` returns 409 because the built-in backup copies a SQLite file.

- Apps can check a server before sign-in with `GET /api/server-info`. It reports the build version, the API version range, optional features, and which sign-in methods are available, without exposing hosts, paths, or configuration. The versioning policy is in `docs/openapi.yaml`.

- Windows ARM64 releases include a native Lit Ledger ZIP with its SHA-256 checksum listed in `checksums.txt`.

- The development container installs GitHub's native MCP server and registers it with Codex for trusted Lit Ledger workspaces.

- Instance administrators can find failed EPUB malware scans in the audit log. Repeated failures for the same validated transfer share one record.

- Reading devices shows a newest-first URL for KOReader's **Sync catalog** option so incremental downloads can find newly published EPUBs.

- OPDS readers can open embedded JPEG, PNG, GIF, and static WebP covers for published local EPUBs from the catalog, search results, or collections. Cover media type names are case-insensitive. The cover uses the same reading-device credential as the ebook.

- Readers can opt into KOReader progress sync when they create a reading-device credential. Download the same published EPUB on two devices to resume at the saved position.

- Library administrators can preview and split a verified Calibre copy from a shared book. The chosen download moves to its own catalog book. Reading history, curated metadata, and published uploads stay on the original. A later Calibre sync preserves the two source associations.

- Administrators of a book's library can compare its linked Calibre copies in Book Detail. The Calibre history dialog shows source IDs, UUIDs, publication dates, ISBNs, and available formats. It flags missing or ambiguous evidence.

- Readers can browse curated collections in KOReader and search for published EPUBs within a collection.

- Readers can sort a KOReader library or title search by recently published EPUB copies.

- Readers can download books with a reading status for StoryGraph from Import / Export. The file includes their reviews. Ratings transfer for books marked read.

- Bulk metadata enrichment lists conflicting editions under Skipped in the job audit. Librarians can review the matches on the book before applying catalog fields. The audit includes conflicts on fully populated books. Verified ISBN matches stay eligible when a comic issue number is written with or without a number sign or intervening space.

- Readers that require absolute OpenSearch templates can search published EPUBs when the server operator sets `OPDS_PUBLIC_ORIGIN`. IPv4 origins use four decimal octets so readers agree on the catalog address.

- Readers can search their library's published EPUB catalog by title in KOReader.

- Readers can browse and download clean published EPUBs in KOReader with a library-specific OPDS credential they create and revoke in Reading devices. The catalog checks current library access when it loads.

- Library administrators can remove one uploaded EPUB copy from Book Detail. The editions, other copies, and print loans remain available.

- Contributors can publish a reviewed EPUB from Book Detail. Publication requires the saved choice to match the edition shown in the browser, and the download appears with that edition.

- Contributors can compare a clean staged EPUB with the catalog book in Book Detail and save an existing or distinct EPUB edition choice before publishing.

- Contributors can stage a private EPUB through Book Detail, retry an interrupted upload, and check or discard the staged copy on local-storage servers.

- Book Detail shows published EPUB copies beside their editions and lets authorized readers download each copy. Canceled downloads reset their controls. Print editions and loan history stay visible alongside them.

- Library readers can download clean, published local EPUB attachments with a bearer session. The download API supports byte ranges for resuming transfers.

- Contributors can publish a reviewed local EPUB to an existing or distinct edition. Library readers can list the published attachments, and the library's copy survives private upload cleanup.

- Contributors can save an edition choice for a clean staged EPUB. They can select an existing EPUB edition or request a distinct edition for a book in the same library.

- Local servers can scan staged EPUBs through a private ClamAV socket. The uploader sees the scan state, temporary failures retry, and a detection rejects the upload.

- The private upload status API now reports EPUB title and creator suggestions after a background format check. It also reports when the staged bytes changed or the file could not be recognized as an EPUB.

- Contributors can stage and retry private EPUB uploads through the local upload API. Servers sharing the storage root coordinate each upload session independently. Staged files wait for validation and edition review before they can enter the catalog.

- Add an operator command to restore a moved legacy Calibre cover after verifying the original source UUID. The catalog keeps using that copy when other registered libraries share its relative cover path. Removing the selected source clears the recovered cover.

- Let library admins require single sign-on on email-targeted invitations. A verified recipient can accept the invitation and sign in again with the same provider account.

- Show a copyable invitation link in Memberships. Opening it pre-fills the invitation code on the redemption page.

- Add advisory OpenAI pull request reviews and a weekly evidence-based review of synthetic library journeys.

- Add the media storage boundary: a provider-agnostic `Provider` interface with
  optional multipart and presign capabilities, a local filesystem provider with
  atomic owner-only writes, storage-key validation that refuses traversal
  shapes, and the `STORAGE_*` environment contract. The local provider confines
  every filesystem operation to its root directory handle, so neither a crafted
  key nor a symlink planted inside the media tree can read or write outside it.
  Production deployments refuse to start on local storage unless an operator
  sets the explicit single-node escape hatch, so uploads cannot silently land on
  disposable disk. `storage.New` is the single constructor that turns the
  validated configuration into a running backend. Note that the owner-only
  permissions on the local media tree are a Unix guarantee: Go does not
  translate mode bits into Windows ACLs, so on Windows the tree inherits its
  parent's ACL.

- Make the VS Code development container consistently user-writable for npm,
  install or refresh the latest Codex, OpenCode, and Nanocoder CLIs during
  create/rebuild and every launch with bounded offline restart fallback.

- Migrate Settings theme choices and custom-color disclosure controls onto the
  shared accessible button primitive, including pressed and expanded state
  semantics.
- Preserve theme-card stacking and narrow-width disclosure text wrapping after
  the shared button migration.
- Preserve the disclosure header's card typography and icon sizing when using
  the shared button primitive.

- Add a deterministic dependency-image tag generator and mirror gate so
  Calibre/Ollama supervisor defaults stay synchronized with Compose,
  Dockerfile, and operator-facing deployment anchors.

- Add a fail-fast macOS/VSCodium DevPod launcher that preserves the full
  Dev Container Dockerfile, Features, volumes, and lifecycle commands, plus
  remove editor recommendations unavailable from VSCodium's Open VSX
  registry.

- Add database portability guardrails requiring production repository SQL bind
  placeholders plus current `ON CONFLICT ... DO NOTHING` and
  `ON CONFLICT ... DO UPDATE` upserts to pass through dialect helpers,
  including cross-file constant detection and documented conflict-target
  spacing, keeping SQLite/Postgres query construction from drifting. Calibre
  tombstone upserts now keep their dialect-selected monotonic timestamp
  expression in a named update clause.

- Add a typed `BookCover` UI primitive with deterministic multi-style generated
  fallback art while preserving real-cover routing exclusively through the
  SSRF-hardened `/api/books/{id}/cover` endpoint with cache busting.

- Add a typed `BookCard` UI primitive for uniform clickable catalog cards, with
  stable cover/title/subtitle/footer lanes, optional non-interactive footer
  replacement, and preserved SSRF-hardened cover routing through
  `/api/books/{id}/cover`.

- Add a typed `KV` / `KVList` UI primitive for semantic key/value rows and
  migrate the Book Detail metadata grid to the shared description-list markup.
  Plain success/warning/destructive key/value text now uses AA-guarded semantic
  tone-text tokens.

- Add a typed `FormField` UI primitive for form label/control/help/error wiring,
  including required-state announcement, `aria-describedby` composition,
  `role="alert"` errors, and invalid-state propagation.

- Add `dispatch`, a fourth built-in theme (operational dark: signal-red accent,
  Geist typography, lowercase headings, tighter radii), selectable alongside
  warm/paper/dusk in Settings and onboarding. Theme definitions now carry an
  optional `appearance` (per-theme fonts, radius scale, and heading treatment)
  that `applyTheme` applies at runtime and resets for themes without one, so the
  non-color traits switch with the palette. The web token bridge
  (`web/src/index.css`) and the mobile theme module (`apps/mobile/src/theme/`)
  both gain the theme, and the web/mobile parity test covers all four themes.

- Add a Playwright visual route layout contract for dashboard, library, book
  detail, membership management, activity, and observability routes across
  mobile and desktop widths for all four built-in themes, with token, shell,
  unexpected-API, and document-overflow assertions.

- Add shared-library discovery and direct membership-management APIs:
  `GET /api/libraries` lists libraries visible to the current principal,
  `GET /api/library-memberships?libraryId=...` lists memberships plus user
  summaries for an administered library, and `PUT /api/library-memberships`
  grants, changes, or revokes an existing user's library role with
  transaction-coupled `membership_granted` / `membership_revoked` audit rows.
  The OpenAPI contract and generated TypeScript client now expose these
  endpoints, including a required `libraryId` query object for membership
  listing.

- Add shared-library metadata management APIs: `POST /api/libraries` creates
  shared libraries for instance admins, and `PUT /api/libraries` updates
  library metadata for instance admins or the target library's `library_admin`.
  Both writes are OpenAPI/generated-client covered and record
  transaction-coupled `library_created` / `library_updated` audit rows.

- Add shared-library collection APIs: `GET/POST/PUT/DELETE /api/collections`
  manage curated collections inside a library, and
  `GET/PUT/DELETE /api/collection-books` lists and edits same-library book
  assignments. Readers can browse collections in libraries where they hold an
  active membership, contributors and library admins can manage them, and
  cross-library assignment attempts return 404.

- Add a read-only Memberships admin route at `/settings/memberships`, available
  from Tools navigation, with a managed-library selector and named membership
  table backed by the library-membership APIs.

- Add member-specific role update controls to `/settings/memberships`, allowing
  existing membership rows to be changed between library admin, contributor,
  reader, and revoked roles through the membership upsert API.

- Add membership-management workflows to `/settings/memberships` for granting an
  active existing user by known user ID and for instance admins or target
  library admins to create one-time library-role invitations scoped to the
  selected managed library based on the caller's current role map, while
  keeping pending edits and draft invite fields scoped to the currently selected
  library.

- Add membership candidate search to `/settings/memberships` via
  `GET /api/library-membership-candidates`, allowing instance admins and target
  library admins to find active non-member users by name or email before
  granting a library role.

- Add an append-only administrative audit-event log with SQLite/Postgres
  migrations, an instance-admin `GET /api/audit/events` API, generated
  TypeScript client support, and initial event capture for first-admin
  bootstrap, recovery/OIDC/session actions, invitation create/revoke/redeem,
  membership grants from invite redemption, OIDC start rate-limit denials, and authorized book-format
  download initiation. Critical security/session success audit rows are written
  in the same transaction as bootstrap, invitation create/redeem/revoke,
  recovery and OIDC session creation, logout, and session refresh mutations;
  download audits are recorded before streaming bytes. High-value
  invitation/OIDC/recovery failures, including bootstrap, OIDC start/callback,
  invite redeem, and session-refresh rate-limit denials, emit coarse failure
  rows without raw secrets, audit IP
  attribution honors trusted-proxy configuration, and user-agent values are
  capped before storage/exposure.

- Add a shared mobile design-token/theme module (`apps/mobile/src/theme/`) so
  Expo screens render with the same warm/paper/dusk palette, radius scale,
  density spacing, typography intent, motion durations, and elevation as the
  web app. `ThemeProvider`/`useTheme` follow the system color scheme (warm in
  light mode, dusk in dark mode) with optional theme/density overrides; the
  connect/library-access and OIDC callback screens now use semantic tokens
  instead of ad-hoc colors. A parity test pins the module to the canonical web
  token bridge so the two clients cannot drift.

- Add the Phase 6 library-membership foundation: additive SQLite/Postgres
  `libraries` and `library_memberships` tables, dual-database repository
  contracts, and atomic library-role invitation redemption that binds canonical
  `library:<id>` invitations to membership rows.

- Add Phase 6 library ownership for catalog and import data: books, source
  configs, import history, and Calibre library roots now carry default-library
  backed ownership; LibraryThing TSV/RSS, scheduled source sync, JSON/CSV
  imports, Calibre sync, and dedupe lookups preserve the target library; source
  config labels are unique per library.

- Add a nullable `libraryId` to the notification schema (API + web types) so
  notifications can be scoped to a single library.

- Add native/mobile OIDC authorization-code handoff support via an exact-match
  `OIDC_NATIVE_REDIRECT_URLS` allowlist plus a one-use native handoff verifier,
  generated native start client support for `POST /api/auth/oidc/start`, and an
  Expo mobile sign-in shell that stores bearer sessions in SecureStore.

- Add a high-confidence fuzzy title+author dedupe fallback for imports after
  exact work-key, ISBN, and title+author matches miss. Postgres installs get
  optional `pg_trgm` candidate prefilter/index support when available, while
  SQLite keeps the portable repository-side scorer.

- Add `scripts/clean-node-modules.{sh,ps1}` recovery helper for cross-platform
  `node_modules` state (and `make clean-node-modules` Makefile target).

- Add library-admin authorization for the `admin_scope: library` routes (source
  configurations and imports): a user with an active `library_admin` membership
  can now manage source configs and run imports for the libraries they
  administer, instead of those routes requiring an instance admin. A coarse
  "administers some library" gate at the route middleware is paired with
  per-resource "administers _this_ library" enforcement at every handler, so a
  library admin of one library cannot read, modify, import to, or enumerate
  another library's source configs or import history; cross-library resource
  lookups return 404 (existence hidden) and caller-named target writes return 403. Source-config listings are SQL-filtered to the caller's administered
  libraries. Library-admin create forms now carry the selected administered
  `libraryId` instead of relying on the default library. Enrichment jobs stay
  instance-admin-only pending a `library_id` data-model dimension.

- Add a `library_id` dimension to the ebook-sync feature: `ebook_sync_configs`
  and `ebook_sync_events` now carry an owning library (default-library backed
  for legacy and old-binary rows), and their nine routes move from
  instance-admin-only into per-library `library_admin` enforcement. A coarse
  "administers some library" gate at the route middleware is paired with
  per-resource "administers _this_ library" enforcement at every handler:
  cross-library config/event lookups return 404 (existence hidden),
  caller-named create targets return 403, and config/event listings are
  SQL-filtered to the caller's administered libraries. Ingested events and
  their linked catalog books inherit their triggering config's library, and
  library-admin create forms now carry the selected administered `libraryId`.

- Add a `library_id` dimension to bulk metadata enrichment jobs
  (`enrichment_jobs`, default-library backed for legacy and old-binary rows),
  completing per-library `library_admin` enforcement for the last
  `admin_scope: library` route group — all six `/api/enrichment/jobs/*` routes
  move from instance-admin-only into the coarse "administers some library" gate
  plus per-resource "administers _this_ library" enforcement at every handler.
  Every job now belongs to exactly one library: enqueue and preview resolve the
  filter against (and a running job mutates the metadata of) only the target
  library's books — including explicit `bookIds`, which are intersected with the
  library — so a library admin cannot enrich books elsewhere. Job listings and
  the active-job summary are SQL-filtered to the caller's administered libraries;
  job-by-id reads and cancels return 404 for cross-library jobs (existence
  hidden); enqueue and preview return 403 for a forbidden target library. The
  single-active-job invariant stays server-wide, and the resulting `409 Conflict`
  no longer echoes the active job's id when it belongs to a library the caller
  cannot administer. Operator note: an enqueue that omits `libraryId` now targets
  the default library rather than the entire instance, so a multi-library
  instance admin enriches one library per job.

- Membership-filter the `/api/activity` aggregation and its `/api/activity/stream`
  SSE feed so they no longer leak in-flight job data cross-library. Both the
  snapshot and every stream frame now pass through the same audience policy as
  the underlying routes: an active enrichment job is visible only to a
  `library_admin` of its owning library (instance admins see all), while
  instance-scoped operator activity (Calibre library sync, mega backups, and
  dependency lifecycle) is visible to instance admins only. The endpoints reject
  unauthenticated callers and fail closed for any frame whose owning library
  cannot be resolved. This closes the last service-layer authorization gap in
  Phase 6 (`ActivityService` was previously classified `authenticated` and
  exposed the active enrichment job's id and progress to any signed-in user).

- Membership-filter notification creation fan-out. Persisted notifications sent
  via Web Push and SNS now enumerate only active push-enabled recipients in the
  notification's audience: SYSTEM notifications reach active instance admins,
  and library-scoped notifications reach active instance admins plus active
  members of that library, using a snapshot of the persisted notification model
  for async sends. The universal `/api/events` stream now filters every
  notification frame that names a notification resource against live active-user
  and current admin/membership state before writing SSE bytes, so a signed-in
  user cannot learn another library's notification id, type, category, or
  lifecycle timing from notification events.

- Let scoped library admins choose the target library in the bulk enrichment
  dialog. The web preview and enqueue calls now send the selected top-level
  `libraryId`, while instance admins continue to omit it.

- Add Phase 6.5 shared web design-system primitives under
  `web/src/components/ui/`: `IconButton`, `Avatar`, accessible `Tabs`
  (line/segmented), `DropdownMenu` (with type-ahead and focus restoration),
  a transient `Toast` system with persistent ARIA live regions, an inline
  `Banner` callout, and a determinate/indeterminate `Progress` bar. All are
  keyboard-accessible, WCAG AA-contrast tested, and theme-aware (warm/paper/
  dusk), backed by a shared `status-tone` token map and a `mergeRefs` helper.

- Add a typed, accessible `Stars` design-system primitive for ratings, with
  read-only image semantics, interactive radio-group behavior, keyboard rating
  changes, hover previews, and disabled state. The existing `RatingWidget` now
  delegates to it while preserving rate, clear, and read-only behavior.

- Add a typed, accessible `Switch` design-system primitive for boolean toggles,
  with `role="switch"` semantics, click/keyboard activation, checked and
  disabled states, and theme-token track/thumb styling. Generic boolean
  `SettingField` rows now use the switch instead of checkbox semantics.

- Add a typed, accessible `Segmented` design-system primitive for mutually
  exclusive inline choices, with radio-group semantics, roving focus,
  Arrow/Home/End keyboard changes, disabled options, and theme-token segmented
  styling. `DependencyModeToggle` now uses it for auto/external dependency mode
  selection.

### Changed

- The mobile app is named "Lit Ledger" on the device: `expo.name` in `apps/mobile/app.json` — the source `expo prebuild` uses for the Android `app_name` string resource and the iOS `CFBundleDisplayName` — now matches the store listings and the product name everywhere else, instead of the kebab-case `lit-ledger` that previously showed under the launcher icon. The slug, the `litledger` URL scheme, the `io.litledger.app` bundle id and package, and the `lit-ledger-export.json` export filename are unchanged, as are the server's identity name that `GET /api/server-info` reports and the app's compatibility check against it.

- The EPUB intake service is named on the storage provider boundary: `UploadService` now holds its ephemeral host-local staging behind the `storage.UploadStager` interface, its durable published EPUBs behind `storage.LibraryAssetStore`, and its generated covers on the local provider, instead of one concrete `*storage.LocalProvider` typed field for all three roles. Behavior is unchanged — the local provider still serves every role — and the intake stays local-only until publication, download and the follow paths move onto the provider boundary.

- The Go module is `github.com/Ambiguous-Interactive/lit-ledger`, and the mobile app's bundle id and Android package are `io.litledger.app`. Importers of the module and builds of the app use the permanent identifiers from now on; the URL scheme stays `litledger`. A contract test fails the build if the retired identifiers reappear in any tracked file outside the changelog.

- The web lint runs oxlint before ESLint, and each rule runs in only one of them. oxlint runs every rule it implements natively, including the type-aware and React Compiler rules. ESLint keeps the lit-ledger and security rules. `npm run lint --workspace web` takes about 13 s instead of 24 s. Suppress an oxlint rule with `// oxlint-disable-next-line <rule>`; the rule names are in `web/.oxlintrc.json`. The avatar now resets a failed image while rendering instead of in an effect, so a new image URL shows without a second render.

- Agent instructions format Python with `ruff format`, which the development container installs, instead of `black`, which it does not.

- Lit Ledger is licensed under MIT No Attribution (MIT-0), copyright Ambiguous Interactive. Copies and modified versions no longer need to keep the copyright and permission notice. `CONTRIBUTING.md` asks contributors to sign off commits under the Developer Certificate of Origin, `SECURITY.md` explains how to report a vulnerability privately, and `CODE_OF_CONDUCT.md` adopts the Contributor Covenant 2.1.

- Generate OPDS covers in the background for published EPUBs with missing or unreadable embedded cover art. Uploaded EPUBs remain unchanged.

- Use the libc version required by the SQLite driver to keep catalog access and backups on its supported dependency pairing.

- Update the Calibre dependency image to 9.20.0 and the local observability image to Grafana OTel LGTM 0.42.0.

- Update the mobile animation library to React Native Reanimated 4.8.1.

- Use Alpine 3.25 for the app and supervisor runtime images, Docker dependency-state initialization, and the development ownership-repair helper.

- Update the supervised and standalone Ollama images to 0.40.21.

- Update the web HTML sanitizer to DOMPurify 3.5.1 and the mobile workspace to Expo 58.1.1 and Expo Router 58.0.34.

- Update Vite's React plugin to 6.3.1.

- Update the web workspace to Lucide React 1.87.0.

- Update the web workspace to Lucide React 1.86.0.

- Update Vite to 8.4.1 for development, production builds, and Vitest.

- Use npm 12.2.3 for workspace installs in CI, release builds, and the devcontainer.

- Use GitHub's setup-node 7.2.0 in CI and release workflows.

- Use one native TypeScript 7 compiler for workspace builds and type checks.
  Update the SQLite driver to 1.64.0, Lucide React to 1.85.0, and the web
  event stream and Tailwind class merging dependencies.
- Update the devcontainer to Node.js 26.14.0 and GitHub MCP Server 2.3.0.
- Refresh web, mobile, and Go dependencies, including Lucide React 1.84,
  Vite 8.4, Vitest 5.1.2, Expo 58.1, and the backend JWT library 5.4.
- Update the supervised and standalone Ollama images to 0.40.20 and the
  bundled Grafana observability image to 0.41.2.

- Update the library interface to Lucide React 1.78.0, refresh the backend's
  PostgreSQL and telemetry support modules, and use TypeScript 7 for mobile
  type checking.

- Stop tracking `web/dist/index.html`. The build output no longer dirties the
  working tree, and a tracked `web/dist/.gitkeep` now anchors the embedded
  frontend so `go build` still works on a fresh clone. The frontend build clears
  only `dist/assets` instead of emptying the whole directory.
- Bump the auto-hosted dependency images: Calibre `9.11.0` to `9.13.0` and
  Ollama `0.32.5` to `0.32.6`, across every pinned anchor. The bundled OTel
  LGTM collector moves from `0.29.2` to `0.30.1`.
- Update the backend OpenTelemetry stack to `otel` 1.45 / `otel/log` 0.21.
  The log SDK replaced its bespoke `log.Value`/`log.KeyValue` types with the
  shared `attribute` equivalents, so ring-buffer log attributes are now
  converted through `attribute.Value.AsInterface()`.

- Update the frontend dependency stack: React 19.2.8, Vite 8.2, Vitest 4.1.10,
  ESLint 10.8, jsdom 30, Babel 8, and the Radix/Recharts/Lucide/React Router
  lines. TypeScript stays on 6.x and the Expo/React Native majors stay on the
  56 / 0.86 line; see the session notes for why.
- Adopt Vite's native config loader shapes in `web/vite.config.ts` and
  `web/vitest.config.ts` (`import.meta.dirname`, explicit config extension), so
  the build no longer warns about the loader default planned for the next major.

### Security

- Book detail responses no longer disclose the server's Calibre library layout to members. `GET /api/books/{id}` (and the response body of a successful `PUT /api/books/{id}`) now includes the operator-facing `coverImagePath` only when the caller is an instance admin or an admin of the book's owning library; every other caller's payload omits the key entirely, matching the list endpoint, which never carried it. Members keep rendering covers through `hasCover`, `coverImageUrl` and the cover endpoint, and write paths are unchanged — a `PUT` body without the key still preserves the stored column. The admin edit form's cover-path pre-fill keeps working for admin callers. `docs/openapi.yaml` documents the field as admin-only and the generated domain type reflects the split.

- Build the server and supervisor with Go 1.27.5, which fixes standard-library vulnerabilities flagged by the backend scan.

- OPDS EPUB and cover lookups recheck the reading-device credential before opening the copy. Revoking one device leaves the reader's other credentials active.

- Update Expo's Windows development tooling to use `cross-spawn` 7.1.2, which includes the fix for CVE-2026-137199.

- Bind regular web single sign-on to the browser that started it. A callback without the matching cookie leaves the pending sign-in usable in its original browser. A temporary state-store error preserves the cookie for retry.

- Move the Go toolchain to 1.26.7, resolving seven called stdlib
  vulnerabilities: GO-2026-5026 (`golang.org/x/net/idna` Punycode label
  rejection), GO-2026-5972 (`encoding/asn1` recursion depth), GO-2026-6088
  (`encoding/xml` recursion depth), GO-2026-6089 (`net/http` ReadHeaderTimeout
  on the unencrypted HTTP/2 check), GO-2026-6090 (`crypto/tls` post-handshake
  message limit), GO-2026-6091 (`html/template` JavaScript regexp context
  tracking), and GO-2026-6218 (`net/url` quadratic `resolvePath`). The release
  and supervisor images move in lockstep.
- Make the vulnerability gate reproducible: it now analyses the exact toolchain
  pinned in `go.mod` rather than deferring to `GOTOOLCHAIN=auto`, which only
  upgrades an older local toolchain and therefore let a developer on a newer Go
  see fewer findings than CI.

- Resolve three called vulnerabilities reported by `govulncheck`: the Go
  toolchain moves to 1.26.5 (GO-2026-5856, an Encrypted Client Hello privacy
  leak in `crypto/tls`), `golang.org/x/text` to v0.40.0 (GO-2026-5970, an
  infinite loop on invalid input), and `google.golang.org/grpc` to v1.82.1
  (GO-2026-6061, xDS RBAC and HTTP/2 transport server vulnerabilities).

### Fixed

- Staging a private EPUB upload no longer fails with an HTTP 500 when the staging lock directory vanishes between its creation and the registry open. The error surfaced as `storage: opening stage lock: openat .upload-locks/.registry: no such file or directory` once on a macOS CI leg and nothing in the server removes the directory, so acquisition now re-establishes the directory and retries the lock up to three times before reporting the failure, healing a transient external removal while a genuinely missing directory still errors with the attempts noted. The generated-cover store gains a test-only observation seam its takeover contract uses to hold both contenders at the same observed stale version; lock behavior is unchanged.

- Two `lit-ledger migrate` processes on Postgres, which overlapping deploys start, no longer race on a fresh database. Each run takes a session-scoped advisory lock first, so the second waits, sees the finished `schema_migrations`, and applies nothing; previously both could apply the same migration and one failed with duplicate-key errors. Every migration statement then runs on the lock's own connection, so a writer pool capped to one connection cannot deadlock behind the lock, and the lock session ignores an operator-set `idle_session_timeout`, so the server cannot end it mid-apply and silently release the lock. The lock dies with the session, so a crashed holder cannot block the next deploy, and the bounded, best-effort unlock after the apply never blocks one either.

- Exporting all Expo platforms bundles the iOS and Android apps together.

- Settings updates Calibre backup status and history as scheduled or remote backups start and finish, including while an older history page is open.
  Saved Calibre backup configuration also refreshes across tabs.
  Deletion confirmations identify the history record being removed, and active backups recover from missed completion events.

- Settings shows a retry button when backup history or Calibre backup status fails to load. Deleting the last backup on a later page returns to the last available page.

- Settings shows failed deletions in the database backup, Calibre backup, and Calibre library confirmation dialogs. The confirmation stays open until the request finishes.

- Calibre backup previews and restores keep their settings and backup selection visible until the request finishes. Opening a new restore clears errors from the previous request.

- OPDS uses case-insensitive ordering for EPUB titles and collection names. Recently added lists use the same title order when copies share a publication time.

- Bulk metadata enrichment sends competing cover matches to review before saving them to a catalog book, including when provider titles differ only by labels such as Large Print Edition or 2nd ed. The job audit lists those books under Skipped so librarians can compare covers on the book page.

- The metadata-matching evaluation runs after a clean workspace install, including when npm installs Playwright under the web workspace.

- Tabs sharing a web login on HTTPS or localhost stay signed in during session renewal. New tabs and downloads wait for the renewed credential, and a queued change stops if the account switches. An expiry check keeps a replacement login that the browser has already stored. Operator exports and dependency controls send the signed-in credential.

- Signed-in web sessions receive live updates again. A loan returned in another session updates open contact and book histories without a reload. Open pages catch up after renewing or reconnecting the stream.

- On phones, a contact's loan history shows the due date, status, and **Return** button without horizontal scrolling.

- Reopening a contact refreshes its loan history, including returns recorded in another session.

- On phones, Active Loans keeps the contact, due date, status, and **Mark Returned** button visible without horizontal scrolling.

- Active Loans shows the full count and lets librarians page through all active loans. Returning a loan updates the list and refreshes the contact's loan history. The Loans page shows update status until the refreshed count and next return are available. Returning the last loan on a page takes the librarian to the last available page.

- Older local EPUBs gain cover links in OPDS after the server verifies the stored files and finds a supported embedded cover. The upgrade rechecks copies that previously had no recognized cover, and the server retries temporarily unavailable copies.

- Calibre backup failures appear in history and keep copied files available for offline recovery. Verification and restore detect incomplete file manifests from earlier backups. Retention keeps catalog snapshots when a later backup contains only book files and excludes snapshots with missing recovery paths.

- Calibre upgrades keep verified file matches for older UUID-backed imports. Syncing another registration during the first sync after the upgrade can still link an exact copy to the existing catalog book.

- Calibre sync keeps a reused UUID-less row’s replacement bytes in version history and requires verified file evidence before using them to match a copy from another registration. Exact-source retries can recover the existing catalog mapping.

- Simultaneous Calibre imports into one library use completed file evidence to group matching copies and retain both download paths. Canceled syncs record their outcomes. Removing or repointing a registration releases other imports while the old reader closes.

- Calibre sync can group new copies that share a verified file within the same Lit Ledger library, even when the Calibre libraries store different sets of formats. Source-specific downloads are retained. Conflicting publication years, ambiguous file matches, and ISBN and file matches that identify different books keep the copies separate.

- Calibre sync records a verified ISBN for metadata enrichment when the catalog book has no ISBN. A repeat sync can fill the identifier for safely matched existing copies. If a source row or its format file changes between reading Calibre and publishing the match, the sync records the source presence and checks the ISBN again on the next sync. A partial set of readable formats cannot drive matching for an ISBN-bearing record.

- A Calibre schedule edit returns 404 if the schedule is deleted or replaced after the request reads it. A successful edit preserves the schedule's creation date and run history.

- Changing or removing a Calibre registration stops the old sync from publishing books and downloads against the updated registration. A scheduled sync interrupted by a path change records its failure on the retained schedule. Removing the registration retires its timers. Disabling or deleting a schedule prevents it from starting new work. A replacement schedule starts without the removed schedule's run status, even if a previous tick finishes during replacement.

- Calibre sync keeps distinct same-title works, such as a short story and its novel adaptation, in separate catalog records with their own downloads. A matching ISBN or file digest can still group copies unless their known publication years conflict. A first match fills missing author and tag links. Reconnecting a verified source with a revised file retains the catalog book and curator edits.

- Bulk metadata enrichment sends single-author records with a blank publication date to review when a title search finds an ISBN and an additional coauthor.

- KOReader title searches keep the selected Recently added order in the library catalog and in collections.

- Bulk enrichment sends comic issues to Skipped review when their issue numbers conflict across series-title formats or when the same issue number belongs to different explicitly labeled runs.

- Bulk enrichment sends whole and fractional comic issue conflicts to Skipped review. Equivalent spellings such as `#½`, `#1/2`, and `#1 / 2` can still enrich the same issue.

- Bulk enrichment sends conflicting marked comic issue identifiers to Skipped review before applying catalog fields or covers, even when a provider verifies the ISBN. Fullwidth issue formatting also preserves competing-edition checks.
- Bulk enrichment sends substantially incompatible titles to manual review even when a provider verifies the ISBN and publication dates are missing or agree.

- Resume queued bulk metadata enrichment automatically when the database
  recovers from a startup repair failure.

- Keep unrecorded bulk metadata outcomes visible after a restart. Job Detail
  distinguishes unknown outcomes from jobs that never started and lets
  librarians page through all book outcomes before retrying.

- Retry bulk metadata audit writes without rerunning enrichment. If the
  outcome cannot be confirmed, the job reports the audit failure and keeps
  pending books available for inspection before a retry.

- Bulk metadata enrichment asks for manual review when verified sources return unrelated titles for one ISBN, or when a matching ISBN points to a substantially different title and publication year from the catalog.

- Dialogs keep keyboard focus inside when their form controls are disabled during a request.

- Match canonically equivalent title spellings across metadata providers even when they contain long runs of accent marks.

- Group equivalent valid ISBN-10 and ISBN-13 results on one metadata picker card and show both provider names.

- Keep failed Ebook Sync attempts from leaving an unlinked catalog book that would be duplicated on retry.

- Keep the setup wizard on the theme step when saving fails. Show the submitted theme and its error if the user goes Back and reopens the step during the save.

- Keep custom theme edits in Settings when a save fails. Show retry beside the color controls and preserve newer edits while an earlier palette is saving.

- Label the custom theme color controls in Settings, show keyboard focus on the color pickers, and explain invalid hex values before saving.

- Check for cancellation before publishing a local media write so retries can reuse the same key and existing files stay intact.

- Open the catalog for library members after sign-in without routing them through instance administrator setup.

- Keep the current bearer session usable when renewal cannot load the user's roles. OIDC login also avoids creating an undisclosed session when the same lookup fails.

- Preserve access for invited readers when a membership read is unavailable after account creation. Successful redemption returns the issued session and the committed library role.

- Keep distinct ISBN-less provider matches selectable across writing systems, including titles that start with meaningful symbols. Check ISBN checksums before grouping matches. Bulk enrichment fills edition details only from compatible candidates and skips books when no provider can verify the requested ISBN.

- Refresh moved Calibre covers and download paths on repeat sync. Keep copies
  in overlapping sources available and withdraw a source when its book UUID
  changes.

- Refresh mapped book titles on repeat Calibre sync when only the source changed.
  Keep curator edits and show both titles for conflicts in Calibre sync history.

- Keep the web `test:watch` command watching for changes when launched from an editor task or another non-interactive shell.

- Mark remaining books as skipped when shutdown interrupts a bulk enrichment job.

- Fix Windows launcher workspace recovery when the optional rimraf tool is missing and native cleanup succeeds.

- Preserve keyboard focus while an open dialog rerenders.

- Upgrade to Echo v5 and its current OpenTelemetry middleware. Move the
  dependency supervisor to the maintained Moby client and API modules.
- Refresh Go and Node LTS toolchains, web and mobile dependencies, development
  tools, and container images. Run database migration contracts against PostgreSQL 19.

- Let new pushes cancel superseded CI jobs while preserving the required failure check.

- Pin the Go toolchain and both production builders to Go 1.26.11, incorporating the November standard-library security fixes. Update Echo to v4.16.6 and x/net to v0.60.0.

- Restore readable label contrast on tinted destructive buttons, including Delete on book detail.

- Carry the media storage root along with a data-directory override. The
  default root is derived from the data directory, but the override rewrote
  only the data directory and database path, so after a move new library files
  would have been written beside the old database. An explicitly externalised
  root is still preserved, and on case-insensitive filesystems a root differing
  from the data directory only by case now re-anchors correctly instead of
  resolving back to the old location.
- Repair development-container Go module and build caches recursively. Both are
  named volumes populated under the image's UID, and `updateRemoteUserUID` can
  renumber the container user afterwards, so repairing only the mount point left
  `go build` and `go test` failing on the cache contents after a rebuild.

- Restore Git-backed checks in bind-mounted development containers by trusting
  only the resolved workspace path instead of silently ignoring Git's dubious
  ownership protection.

- Fix devcontainer shells losing Node.js after a fresh rebuild: the exported
  `NPM_CONFIG_PREFIX` environment variable made nvm (from the devcontainer Node
  feature) abort initialization in interactive shells, so `node` was unresolvable
  and every npm-installed AI CLI (`codex`, `claude`, `opencode`, `nanocoder`)
  failed with `/usr/bin/env: 'node': No such file or directory`. The devcontainer
  now installs a pinned, SHA256-verified Node.js 22 LTS directly at a fixed
  `/usr/local` path instead of nvm (which is documented-incompatible with both
  the environment variable and the `~/.npmrc` user prefix this container relies
  on), removes the `NPM_CONFIG_PREFIX` export (the user-owned npm prefix stays
  configured through `~/.npmrc`), and keeps node/npm resolvable in interactive,
  login, and non-interactive shells alike.

- Fix broken book downloads and cover images. Every authenticated `/api/**`
  route requires an `Authorization: Bearer` header, but the download links and
  cover images were plain `<a href>` / `<img src>` elements, which the browser
  issues itself and cannot attach that header to — so downloads answered 401
  and covers silently fell back to generated art. Book format downloads, backup
  downloads, JSON/CSV exports, and covers now fetch through the authenticated
  path and save or render from a blob. A build-failing contract test rejects any
  new `src` / `href` / `window.open` pointed at an `/api/` route. Covers hosted
  on a remote URL load from that URL directly, since the cover endpoint only
  redirects there anyway and reading a redirected cross-origin body would
  require CORS headers cover CDNs do not send; the URL is validated to the same
  rule the server applies and is now requested with `referrerPolicy`
  `no-referrer`. List responses now carry only validated remote cover URLs so
  library-grid cards preserve CDN covers without following the authenticated
  redirect; embedded URL credentials are rejected without erasing an unrelated
  valid remote cover. A failed JSON/CSV export reports the error instead of
  silently doing nothing.

- Fix book downloads and covers resolving against the wrong Calibre library. A
  format's stored path is relative to the library its book synced from, but the
  server resolved every book against the first active library, so with more than
  one active library a book in any other one 404'd — and, where two libraries
  used the same relative layout, the endpoint could serve the other library's
  file. Both surfaces now resolve against the libraries the book is actually
  mapped to, trying them in a deterministic order. Only a book with no Calibre
  mapping at all keeps the previous first-active-library behaviour: a book whose
  libraries have all been deactivated resolves to nothing rather than falling
  back to a library it was never synced from. Failed media lookups now log which
  of the six branches refused, while the response body stays opaque.

- Let compact empty states wrap. A compact empty state laid its icon, title, and
  action on a single non-wrapping row, so one whose title echoes user input —
  such as the settings search zero-results state — could overflow its container
  at mobile widths.

- Clear stale membership candidate selections and cached search results after
  granting an existing user from `/settings/memberships`, so repeated searches
  cannot offer a user who was just added and search edits cannot submit an old
  selected user ID.

- Keep `/settings/memberships` candidate result buttons out of search status
  live regions, limiting screen reader announcements to the persistent
  non-interactive search status and result-count text.

- Reject any caller-supplied `libraryId`, including explicit zero or null, on
  `POST /api/libraries` create requests so the response contract matches the
  documented create schema.

- Prevent completed setup/onboarding users from seeing a transient wizard frame
  while the app replaces stale `/setup` or `/onboard` URLs.

- Preserve theme appearance traits while previewing and saving custom colors in
  Settings, so editing Dispatch colors no longer resets Geist typography, tight
  radii, lowercase headings, or chart colors.

- Apply each theme's heading-weight token in `.ll-serif` so Dispatch headings
  use the configured lighter weight instead of writing an unused CSS variable.

- Restore AA contrast for Warm/Paper/Dusk muted text fallbacks and Dispatch/Dusk
  warning text on tinted warning surfaces, including persisted built-in theme
  canonicalization for legacy token values.

- Prevent the Observability latency filter controls and selected-route badge
  from widening the page on mobile by allowing shared panel actions,
  percentile controls, and long route labels to wrap.

- Surface setup wizard completion-save failures inline instead of only logging
  them, and omit empty filesystem dialog descriptions so blank optional slots do
  not create empty ARIA description wrappers.

### Changed

- Bump the pinned GitHub Actions used by CI and the release workflow
  (`actions/checkout`, `actions/setup-go`, `actions/setup-node`,
  `actions/cache`, `actions/setup-python`) to `v7`, and the devcontainer Node
  feature to `2.1.0`. Release artifacts are unchanged; the build steps that
  produce them run on newer action majors.

- Bump Ollama `0.32.0` to `0.32.5` and the bundled OTel LGTM collector `0.29.0`
  to `0.29.2`. Operators pull different images on the next dependency start.
  All eight pinned Ollama locations move together, so the supervisor, `docker
compose`, a bare `docker run` of the supervisor image, and the standalone
  `ollama` profile all agree.

- Bump the auto-hosted dependency images: Calibre `9.9.0` to `9.11.0`, Ollama
  `0.30.8` to `0.32.0`, and the bundled OTel LGTM collector `0.28.0` to
  `0.29.0`. Operators pull different images on the next dependency start. All
  seven pinned locations move together, so `docker compose`, a bare
  `docker run` of the supervisor image, and the supervisor's own defaults agree.

- Migrate the Settings route onto the production design system: the header now
  uses the shared page shell (eyebrow, serif title, description, and the
  Reset-all action in the action slot) and drops the duplicated "Application
  Settings" title card, search zero-results and empty backup/history bodies use
  the shared empty-state presentation, and every inline status message (theme
  save, backup create/verify, Calibre backup run/verify/config-save, Calibre
  restore, library add and sync-trigger, data-directory validation/restart, and
  the Calibre enable toggle) renders through the shared banner primitive.

- Unify inline status callouts across the app on the shared banner primitive.
  Import outcomes, Calibre library and library-detail errors, recommendation
  errors, ebook-sync and source-config admin notices, enrichment-filter and
  dependency-mode warnings, dependency remediation hints, and the truncated
  directory-listing notice previously hand-rolled three different tinted
  surfaces with inconsistent icons and live-region roles; they now share one
  tone surface and announce the same way everywhere.

- Re-baseline the production design tokens onto the reworked Claude Design export
  as the single source of truth: density tightens (compact/comfortable/spacious
  row heights now 42/52/64px on web), the dusk primary accent moves to `#c4742f`,
  and warm/paper/dusk secondary-text values are refreshed. Primary-button
  hover/pressed shades are now computed to stay above WCAG AA against their label
  (dark themes lighten, light themes darken), so the brighter accents remain the
  identity color without dropping any button state below 4.5:1. The mobile theme
  pins compact rows to the 44px touch-target floor (the one intentional
  web/mobile divergence). The `design-system/` prototype contract checker was
  rebuilt for the reworked export structure (store-driven harness, store-derived
  loans rows, kebab-case HTML entrypoint).

- Migrate the public auth/login, first-admin bootstrap, invite redemption, and
  OIDC callback states onto the production design-system shell. These screens
  now use semantic auth panel tokens, serif accessible headings, the
  design-system brand eyebrow, and shared `Banner`-backed error surfaces instead
  of one-off alert text styling.

- Migrate setup and library-seed onboarding onto a shared design-system shell.
  The setup wizard and first-library path picker now share the production brand
  eyebrow, serif current-step headings, semantic token surfaces, and
  `Banner`-backed setup warning/error/success states while preserving existing
  setup progress, Calibre/import configuration, and navigation behavior. Setup
  navigation now also guards delayed success timers and dependency-mode retries
  so Back/Continue interactions cannot advance stale steps or silently drop
  Calibre/Ollama mode choices.

- Migrate the dashboard header onto a shared production page shell with the
  design-system eyebrow treatment, serif token-scale page title, and
  `Button`-backed Add Book action while preserving existing dashboard stat-card,
  empty/error, source/media strip, and navigation behavior.

- Migrate the Library page header onto the shared production page shell with the
  design-system catalog eyebrow, serif token-scale page title, and shared
  `Button` actions for search exit, enrichment, and add-book flows while
  preserving existing search, filter, grid/list, selection, and pagination
  behavior.

- Migrate the Library empty catalog body to the shared empty-state primitive,
  preserving the title/description copy and add-book route.

- Migrate the Library filtered empty-results body to the shared empty-state
  primitive, preserving the existing copy and Clear Filters command. The shared
  `EmptyState` primitive now supports typed command actions rendered as native
  buttons in addition to internal navigation links.

- Migrate the Library search empty-results body to the shared empty-state
  primitive, preserving the query-specific title and Clear search behavior. The
  shared `EmptyState` action model now supports optional Lucide icons for link
  and button CTAs.

- Add an accessible loading-region contract around Library grid/list skeletons,
  preserving the existing skeleton layouts while exposing `aria-busy`, polite
  live updates, and stable view-mode hooks.

- Wrap Library catalog/search fetch failures in a Library-scoped
  `DataErrorState` contract, preserving subtle status semantics and retry
  behavior while exposing stable query/view-mode hooks.

- Refine the Library bulk selected-action bar with a polite selection status, a
  named Clear / Enrich selected action group, selected-count hooks, and a
  mobile-first stacked-to-inline layout while preserving disabled job behavior.

- Migrate the Library filter controls onto the design-system form contract. The
  filter panel now exposes a named region, visible labels for category/tag/
  language/status/sort controls, semantic source and media-type groups, an
  active-filter marker, and a mobile-first stacked layout while preserving
  URL-backed filtering.

- Migrate Library grid/list bulk selection controls to the shared `Checkbox`
  primitive, with stable selected-state hooks for cards and rows, selected-row
  table styling, and coverage that checkbox clicks do not navigate away from the
  Library route.

- Refine the Library list body with a named `Library books` table, stable
  density hooks, compact row cell padding, selected-row table styling, and a
  responsive minimum table width for narrow viewports.

- Refine the Library grid body with a stable grid hook, comfortable density
  markers, mobile-safe `auto-fill` card tracks, matching loading-skeleton
  spacing, tighter small-screen gaps, and min-width-safe card wrappers while
  preserving shared book-card rendering and bulk selection.

- Complete the Library responsive mobile layout audit. Search controls now use
  labeled search semantics plus min-width-safe mobile-first wrappers, view
  controls expose pressed state, view and pagination controls stack or wrap on
  narrow screens, search mode no longer renders an empty view-toggle
  placeholder, and the app shell main column no longer lets wide list tables
  widen the whole page.

- Migrate the Book Detail success header onto the shared production page shell
  with the design-system eyebrow treatment, serif token-scale page title,
  subtitle/source/media summary row, and shared `Button` actions for back,
  Calibre history, edit, and delete while preserving the existing detail body,
  history dialog, edit route, and delete confirmation behavior.

- Migrate the Add/Edit Book form header onto the shared production page shell
  with the design-system eyebrow treatment, serif token-scale page title,
  loaded-book edit context, and accessible shared back action while preserving
  the existing form card, metadata editor, submit/cancel flow, and route
  behavior.

- Migrate the Add/Edit Book form's core fields onto the shared `FormField`
  primitive and make the page-count/language pair mobile-first so it becomes a
  two-column group only at the `sm` breakpoint, preserving existing field values,
  submit/cancel behavior, and mutation flow.

- Migrate the Add/Edit Book form's cover image path onto the shared filesystem
  browser in file mode with image-extension filtering. Browser-picked files
  under the active Calibre root, including canonical filesystem paths returned
  for symlinked roots, are stored and submitted as Calibre-relative
  `coverImagePath` values. Edit mode opens the picker at the canonical active
  root instead of treating the saved relative cover path as a directory. The
  Browse action waits for the active-root queries, and absolute filesystem paths
  plus URL-shaped values are blocked with a field-level accessible error.

- Migrate the Add/Edit Book form-level validation and mutation failures onto the
  shared `Banner` error status, giving title/page-count and API-failure messages
  consistent design-system styling plus `role="alert"` semantics.

- Migrate the Book edit metadata editor's relationship save and quick-add
  failures onto the shared `Banner` error status, and wire the author/category/
  tag add controls through shared `FormField` labels and descriptions.

- Migrate the Book edit metadata editor's linked authors, categories, and tags
  to semantic lists with shared `IconButton` remove affordances, including
  accessible labels and hover titles.

- Migrate the Book Detail authors/categories/tags body section to named semantic
  lists while preserving async lookup labels, fallback IDs, and tag color dots.

- Migrate the Book Detail Available as, Editions & Copies, and populated Loan
  History row groups to named markerless lists with shared `Button`-styled link
  actions while preserving download and navigation targets.

- Migrate Book Detail delete mutation failures to the shared `Banner` error
  status while preserving the existing dialog copy and controls.

- Migrate Book Detail loading, load-error, invalid-ID, and missing-book fallback
  states to the shared page shell and back action while preserving retry and
  not-found copy.

- Migrate Book Detail empty Editions & Copies and Loan History card bodies to
  the shared empty-state primitive while preserving existing empty copy.

- Keep the Book Detail Authors, Categories & Tags card visible while
  relationship data loads or fails, using shared skeleton and retry error
  affordances while preserving linked, fallback, empty, and last-known
  relationship data during failed background refetches.

- Expose Book Detail Loan History loading as a named busy status with stable
  hooks while preserving the existing skeleton layout.

- Migrate Book Detail metadata-enrichment fetch/apply success and failure
  statuses to the shared `Banner` primitive while preserving copy, roles, and
  apply-selection behavior.

- Refine Book Detail metadata-enrichment source summaries into named semantic
  lists for current and previous enrichment sources while preserving row content
  and expand controls.

- Refine the Book Detail metadata-enrichment Apply to Book table with an
  accessible name/description, clearer per-field source select names, and a
  named apply/dismiss action group while preserving dynamic apply counts.

- Migrate the Contacts page header onto the shared production page shell with
  the design-system eyebrow, serif token-scale page title, and existing Add
  Contact dialog action while preserving search, loading/error/empty states,
  cards, and pagination behavior.

- Migrate the Active Loans page header onto the shared production page shell
  with the design-system eyebrow, serif token-scale page title, and existing
  successful-load loan summary while preserving loading/error/empty states, loan
  rows, return actions, and mutation-error behavior.

- Migrate the loaded Contact Detail header onto the shared production page
  shell with the design-system eyebrow, serif token-scale contact title,
  Back/Edit shell actions, and existing email/phone summary while preserving
  contact information, loans, edit dialog, return actions, and mutation-error
  behavior.

- Migrate Contact Detail loading, load-error, invalid-ID, and missing-contact
  fallback states onto the shared production page shell with serif fallback
  titles and a shared Back to Contacts action while preserving skeleton, retry,
  and not-found copy.

- Refine the Contact Detail information card with stable hooks, heading
  semantics, and the shared semantic `KVList`/`KV` key/value primitive while
  preserving optional name, email, phone, address, and notes content.

- Refine the Contact Detail Edit Contact dialog with shared `FormField` wiring
  for name, email, phone, address, and notes plus a shared error `Banner` for
  update failures while preserving prefill, submit, close, and mutation
  behavior.

- Refine the Contact Detail loans card with stable hooks, a named busy loading
  status, a shared compact empty state, and an accessible table name for
  populated loans while preserving View all loans, per-loan status badges,
  return actions, and mutation-error behavior.

- Refine the Active Loans page body with a stable body hook, named busy loading
  status, shared empty-state coverage, and an accessible table name for
  populated loans while preserving contact links, overdue highlighting, status
  badges, return actions, and mutation-error behavior.

- Refine Contact Detail and Active Loans return-failure messages to use the
  shared error `Banner` with alert semantics while preserving return actions,
  pending state, query invalidation, and retry behavior.

- Refine the Contacts page body with stable hooks, a named busy loading status,
  shared empty/filtered-empty state coverage, and a named semantic contacts list
  while preserving search filtering, contact cards, Add Contact affordances,
  detail links, and pagination behavior.

- Refine Contacts cards so optional email, phone, and notes render through the
  shared semantic `KVList`/`KV` primitive with stable per-card detail hooks and
  labelled contact-detail lists while preserving card titles, detail links, and
  filtering behavior.

- Refine the Contacts name filter into a named search form with shared
  `FormField` label wiring, a stable `contacts-filter` hook, and searchbox
  semantics while preserving placeholder text, local filtering, and
  filtered-empty behavior.

- Refine Contacts pagination into a named navigation landmark with a live range
  status, stable pagination hooks, and a labelled Previous/Next action group
  while preserving limit/offset requests, disabled states, and page navigation.

- Refine the Contacts Add Contact dialog with shared `FormField` wiring for
  name, email, phone, address, and notes plus a shared error `Banner` for create
  failures while preserving submit, reset, and close behavior.

- Migrate the top-level Activity and Observability pages onto the shared
  production page shell with stable root/header hooks, design-system eyebrows,
  and serif token-scale titles while preserving activity loading/error/SSE
  behavior, observability realtime invalidation, and panel composition.

- Migrate the Activity drill-down route onto the shared production page shell
  with stable root/header/title hooks, a shell-level Back action and status
  badge, and the existing progress affordance while preserving OTel filter
  params, tab fetching, empty/record states, and terminal polling-stop behavior.

- Refine Activity drill-down Logs/Spans/Events signal states with named busy
  loading statuses, compact shared retry error states, and shared empty-state
  hooks while preserving lazy tab fetches, OTel activity filter params, record
  rendering, retry behavior, and terminal polling-stop behavior.

- Refine the Observability Active jobs panel so per-job meters render through
  the shared `Progress` primitive with accessible job-specific names and
  canonical clamping/ARIA semantics while preserving visible percent labels,
  status badges, empty/error states, and `/api/activity` query behavior.

- Refine the shared Activity jobs list so each row meter renders through the
  shared `Progress` primitive with canonical clamping/indeterminate ARIA
  semantics while preserving drill-down links, status badges, cancel controls,
  diagnostics, and finite visible percent labels.

- Refine the Activity drill-down header so its activity progress meter renders
  through the shared `Progress` primitive with canonical
  clamping/indeterminate ARIA semantics while preserving the stable progress
  hook, accessible label, page shell, status badge, tabs, and OTel query
  behavior.

- Refine Activity drill-down Logs, Spans, and Events populated record tables
  with explicit accessible names while preserving tab activation, OTel filter
  params, row rendering, table columns, and existing empty/loading/error states.

- Refine the Observability Logs and Live event tail populated record tables
  with explicit accessible names while preserving severity filters, export
  menus, row rendering, load-older behavior, realtime event ordering, and
  existing empty/error states.

- Refine the Observability Latency route-grouped chart legend so drill-down
  entries render as native buttons while preserving non-interactive legend
  labels, swatch styling, route filter requests, keyboard activation, and
  clear-filter behavior.

- Refine the Observability Latency active route-filter clear action with a
  specific accessible name while preserving the visible Clear label, button
  type, route-filter badge, unfiltered request restoration, and chart legend
  state.

- Refine the Observability Dependency health aggregate healthy/degraded status
  badges with specific accessible names while preserving visible badge text,
  per-dependency row statuses, reasons, empty/error states, and
  `/api/system/status` query behavior.

- Refine the Observability Active jobs row status badges with job-specific
  accessible names while preserving visible status text, badge variants,
  progress bars, progress labels, empty/error states, and `/api/activity` query
  behavior.

- Refine the shared Activity jobs list row status badges with job-specific
  accessible names and stable activity-key disambiguators while preserving
  visible status text, badge variants, drill-down links, cancel controls,
  progress meters, diagnostics, empty/loading/error states, and compact
  rendering.

- Refine Import/export and Ebook sync history-table status badges with
  row-specific accessible names and stable import/event id disambiguators while
  preserving visible status text, badge variants, semantic tone classes,
  filenames, record counts, format badges, deletion controls, pagination, and
  existing empty/loading/error states.

- Refine Import History row delete controls with row-specific accessible names
  and stable import id disambiguators while preserving icon-only rendering,
  disabled mutation state, row filenames/fallback labels, status-badge names,
  pagination, and existing empty/loading/error states.

- Refine Import file picker controls with explicit accessible names for
  LibraryThing TSV, CSV, and JSON import inputs while preserving dropzone copy,
  accepted file types, file-selection state, CSV header detection,
  mutation/reset behavior, import outcomes, history labels, and existing
  empty/loading/error states.

- Refine CSV import column mapping controls with column-specific accessible
  names while preserving visible column headers, auto-detected mappings,
  skip-field options, CSV file selection, import submission filtering,
  file-picker labels, import outcomes, history labels, and existing
  empty/loading/error states.

- Refine Ebook sync config action controls with config/feed-specific accessible
  names for Start/Stop/Delete, webhook-copy, and Atom feed-copy actions while
  preserving visible labels, icon-only copy rendering, running/disabled states,
  confirmation flow, config cards, event status names, and existing
  empty/loading/error states.

- Refine Ebook sync config status badges with config-specific accessible names
  and stable config id disambiguators for Active/Inactive, method, and Running
  badges while preserving visible badge text, variants, folder/webhook cards,
  running-state rendering, action-control names, event status names, and
  existing empty/loading/error states.

- Refine Calibre library card and list-row status badges with library-specific
  accessible names and stable library id disambiguators while preserving visible
  Synced/Never synced/Inactive text, badge variants, icons, grid/list toggles,
  sync actions, detail navigation, schedule summaries, and existing
  empty/loading/error states.

- Refine Calibre library grid and list sync controls with library-specific
  accessible names and stable library id disambiguators while preserving visible
  grid labels, icon-only list rendering, disabled/spinner states, sync mutation
  routing, detail actions, grid/list toggles, and existing status-badge names.

- Refine Calibre library detail overview and sync-history status badges with
  library/run-specific accessible names and stable library plus sync-run id
  disambiguators while preserving visible badge text, variants, overview
  metadata, recent/history table rendering, detail sync controls, schedule
  validation, tabs, and existing empty/loading/error states.

- Refine Calibre library detail schedule controls with schedule-kind-specific
  accessible names for sync/backup mode toggles, create/update actions, delete
  actions, and delete-dialog controls while preserving visible button text,
  selected-mode variants, interval/cron editing, enabled toggles, mutation
  states, validation errors, schedule badges, tabs, and existing
  empty/loading/error states.

- Refine Calibre library detail schedule status badges with
  schedule-kind-specific accessible names and stable library id disambiguators
  for Enabled/Paused/Not configured badges while preserving visible badge text,
  variants, schedule cards, mode controls, create/update/delete labels,
  validation errors, tabs, and existing empty/loading/error states.

- Refine the Calibre library detail Sync now action with a library-specific
  accessible name and stable library id disambiguator while preserving visible
  button text, loading/disabled state, sync mutation routing, cache
  invalidation, detail tabs, schedule controls, and existing empty/loading/error
  states.

- Refine Calibre overlap row library-count badges, per-library presence badges,
  and View history links with book/library-specific accessible names and stable
  book plus library id disambiguators while preserving visible badge/link text,
  title resolution, sorting, history URLs, table columns, and existing
  empty/loading/error states.

- Refine Sources settings enabled/disabled status badges with config-specific
  accessible names and stable config id disambiguators while preserving visible
  badge text, connector labels, source action buttons, import upload controls,
  delete affordances, add-source dialog behavior, and existing empty/loading
  states.

- Refine Sources settings Test/Sync/Import/Delete controls with config-specific
  accessible names and stable config id disambiguators while preserving visible
  button text, upload-button semantics, connector capability gating, mutation
  disabled states, toast messages, status badges, delete confirmation,
  add-source dialog behavior, and existing empty/loading states.

- Refine Setup wizard Calibre draft Pending/Success/Failed status badges with
  row-specific accessible names while preserving visible badge text, variants,
  multi-library draft rendering, save/skip behavior, failure acknowledgement,
  warning banners, schedules, and existing race guards.

- Refine Setup wizard completion summary Done/Skipped badges with step-specific
  accessible names while preserving visible badge text, variants, icons, summary
  row labels, finish persistence, error handling, and wizard-completion cache
  behavior.

- Migrate the production web UI off raw Tailwind palette color classes
  (`text-emerald-500`, `bg-green-100`, solid `bg-green-600` status badges,
  `gray-*` chrome, etc.) onto the semantic design-token vocabulary
  (`text-success`/`bg-success-bg`, `text-warning`, `text-destructive`,
  `text-info`, `bg-card`, `text-muted-foreground`, …) and shared
  `Button`/`Badge` primitives across dashboard, library, book detail, loans,
  contacts, recommendations, settings, setup, ebook-sync, import/export,
  notifications, and filesystem/observability surfaces. Status indicators now
  track the selected warm/paper/dusk theme correctly — previously their `dark:`
  color variants keyed off the OS `prefers-color-scheme` and ignored the
  in-app theme choice. A build-time guard prevents new raw palette classes.

- Add theme-aware observability chart colors and non-color stroke cues backed by
  design-system chart tokens, so request-rate, latency, and logs panels adapt
  across warm/paper/dusk and custom dark themes.

- Fix warm/paper warning status contrast and Dusk warning foreground
  canonicalization so warning icons, dots, and text meet contrast targets on
  warning-tinted surfaces.

- Fail closed in library-targeted web create forms when a scoped user has no
  administered libraries, showing an explicit library-admin access message
  instead of offering a submit path without `libraryId`.

- Normalize Calibre and folder watcher queued-event drain loops to conventional
  counted iteration and add boundary coverage for non-positive drain limits.

- Bump the `dep-state-init` image to `alpine:3.24` and align Ollama dependency
  tags to `ollama/ollama:0.30.8` across supervisor defaults and compose deploy
  paths so manual and auto-hosted dependency modes resolve the same tags.

- Start the Claude Design UI overhaul in the web app by adding the production
  design contract, warm/paper/dusk token bridge, updated shared UI primitives,
  revised admin shell chrome, tokenized status pills, and designer book-cover
  fallback styling with AA contrast guards. `PLAN.md` now tracks the remaining
  Phase 6.5 design-system migration, accessibility, visual-regression, and
  mobile parity work.

- Tighten the Claude Design prototype contract: the design entrypoint now uses
  a kebab-case filename, loan tabs/counts and mobile loan summaries derive from
  fixture data, the catalog layout tweak changes the visible catalog artboard,
  editable flow inputs stay editable, and the canvas waits for sidecar
  hydration (or an explicit timeout) before accepting persisted-state edits.

- Route book and loan API behavior through membership-aware services in the
  live router, including book/search/count/media/feed visibility, book-scoped
  metadata/recommendation/Calibre checks, user-content visibility checks, and
  loan read scoping. Router source contracts now pin this wiring.

- Scope notifications to libraries: a notification with a `libraryId` is visible
  only to that library's active members, a notification without one is a SYSTEM
  notification visible only to instance admins, and instance admins see every
  notification. The notification list, detail, unread-count, mark-read,
  mark-all-read, delete, and SSE stream endpoints now enforce this membership
  scope, returning 404 for notifications the caller cannot see.

- Scope import-history reads and deletes to libraries the caller administers and
  JSON/CSV exports to the caller's active library memberships, with instance
  admins retaining global visibility. Import-history detail/delete now returns
  404 for inaccessible records, list totals reflect only administrable records,
  imports take cross-library `libraryId` from the query string before multipart
  parsing, and exports include only visible books plus their referenced authors,
  tags, and categories.

- Batch JSON/CSV export relation hydration and cache CSV category imports so
  scoped exports/imports avoid per-relation repository lookups while preserving
  deterministic output ordering and missing-relation diagnostics.

- Simplify membership-aware feed, recommendation, loan, and user-content write
  paths by removing stale handler dependencies and redundant admin-path reads
  while preserving scoped authorization checks for non-admin principals.

- Show the signed-in principal's role and email in the sidebar account control
  instead of a fixed "Admin workspace" label.

- Keep the frontend ESLint dependency guard and cover routing helper compatible
  with ESLint 10 so package upgrade branches fail on real lint issues instead
  of stale major-version policy.

- Switch workspace dependency specs from `file:...` to `"*"` in
  `web/package.json` and `packages/api-client/package.json` for deterministic
  workspace symlink creation (especially on Windows).

- Bound the portable fuzzy title+author dedupe fallback with an input-aware
  normalized title+author candidate prefilter, hard candidate limit, and debug
  diagnostics, and add title/author expression indexes for the exact dedupe
  probe that runs before fuzzy matching. SQLite now uses dedicated normalized
  title/author FTS tables, while Postgres uses indexed normalized title/author
  search vectors so subtitle/description hits cannot fill the fuzzy candidate
  cap and accented legacy rows can still match unaccented imports; fuzzy misses
  no longer fall through to a broad author-only scan.

- `scripts/dev.ps1` and `scripts/dev.sh` now launch the Vite frontend through
  the repo-root npm workspace command and auto-run `npm install` at the repo
  root when frontend readiness fails. Readiness now requires
  `node_modules/vite/package.json`, the root `.bin/vite` shim (`vite.cmd` on
  Windows), and a successful `npm exec --no --workspace web -- vite --version`
  smoke check before the backend build starts. Previously a fresh checkout or
  stale/architecture-mismatched Windows ARM64 shim could fail later with
  `'vite' is not recognized`, forcing operators to discover and repair the
  install manually. The new `install_frontend_deps` orchestrator state appears
  in the visible state stream only when an install is actually needed — a warm
  checkout's state sequence is unchanged. The new optional env
  `LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` (default off; set to any non-empty
  value other than `0` or `false` — case-insensitive — to opt out)
  short-circuits the detect-and-install branch entirely so operators who manage
  their own deps (CI cache restore, bind-mounted node_modules) can keep full
  control. When the opt-out is set but Vite readiness still fails, both
  launchers emit a WARN message naming the env var and the missing or failed
  check so the operator sees the cause-and-effect rather than chasing a
  downstream Vite startup failure.

- Dev launchers (`scripts/dev.sh` and `scripts/dev.ps1`) now verify that
  `@lit-ledger/api-client` and `@lit-ledger/domain` resolve from `web/` after
  `install_frontend_deps` and before frontend start, using a
  `node --input-type=module -e "import.meta.resolve('<pkg>')"` probe that
  mirrors how Vite locates the workspace package. On probe failure the
  launchers emit `STATE: heal_workspace` and run a one-shot auto-heal
  (`scripts/clean-node-modules.{sh,ps1}` followed by
  `npm install --workspaces --include-workspace-root --include=dev --include=optional`
  and a re-probe), guarded by the sentinel
  `LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1` so a recursive failure cannot loop.
  Persistent failure or `LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` opt-out emits a
  fail-fast diagnostic with node/npm/OS versions, the verbatim node probe
  stderr, the failed package name, and remediation pointers
  (`scripts/clean-node-modules.{sh,ps1}`,
  `.llm/skills/quick-launch-dev-troubleshooting.md`). This eliminates the
  silent Vite "Failed to resolve `@lit-ledger/api-client`" startup failure
  that previously surfaced only after `STATE: running` — a broken
  `node_modules/@lit-ledger/*` symlink/junction (typical Windows install
  state churn) no longer turns into a runtime surprise. The Windows
  dev-script-reliability CI lane runs the same probe AND end-to-end exercises
  the heal path (delete `node_modules/@lit-ledger/`, confirm probe fails,
  invoke `clean-node-modules.ps1` + reinstall, re-probe) so the heal code
  stays proven, not aspirational.

- `LIT_LEDGER_DEV_BACKEND_BIN` (new optional env): when set, `scripts/dev.ps1`
  and `scripts/dev.sh` build the development backend to that path and leave it
  in place at shutdown, letting operators pin a stable binary location for
  reproducible cold starts. When unset, the launchers self-allocate a unique
  temp path and remove it on cleanup (no behavior change for existing users).

- CI now publishes a single required status check, **CI Success**, that
  aggregates every CI job (workflow/changelog/PLAN lints, backend and frontend
  lint/tests across the full OS matrix, Postgres migrations, API contracts, dev
  script reliability, the govulncheck scan, supervisor compose integration,
  the cross-platform build artifacts, and the LLM-instructions lint). A pull
  request can no longer appear green or mergeable while any CI job is failing —
  previously matrix and path-filtered checks could not be required reliably, so
  red CI did not block merges. The required check is version-controlled as a
  repository ruleset (`.github/rulesets/main.json`, applied with
  `scripts/apply-rulesets.sh`), and a contract test keeps the ruleset's
  required-check name in sync with the gate. A separate scheduled
  `Ruleset Drift` workflow (push to `main`, daily, and manual) verifies
  GitHub's live rulesets and active branch rules with a read-only
  `GITHUB_TOKEN`, so the maintainers are alerted (the run goes red) if the
  committed ruleset has not actually been applied to `main`. The standalone
  "LLM Instructions Lint" workflow is folded into the main CI workflow and is
  now covered by the gate. Operators must remove any pre-existing required
  status check for the old "LLM Instructions Lint" (the folded workflow no
  longer reports it) and then run `scripts/apply-rulesets.sh` once with an
  admin token so `CI Success` is the sole required status check on `main`; the
  script auto-detects the target repository, fails closed on ambiguous targets,
  applies the committed ruleset, then audits leftover required checks from both
  legacy `contexts` and modern app-scoped `checks`, exiting nonzero until stale
  or duplicate live checks are removed. The folded LLM-instructions lint
  previously ran only when `.llm/**` or related files changed and now runs on
  every CI event to avoid path-filtered required-check timing gaps.

- Per-user profile and preferences APIs. `GET /api/profile` returns the
  authenticated caller's profile and resolved preferences (notification
  channels and reading/browse UX), defaulting to every notification channel
  enabled, the `system` theme, and the `grid` book view when the account has no
  stored preferences row. `PUT /api/profile` updates the caller's display name
  and either preference namespace (a present namespace replaces it wholesale; an
  empty display name or an out-of-range theme / default book view is rejected
  with 400). `GET /api/profile/export` returns a full self-service export of the
  caller's profile, preferences, ratings, reviews, and reading status (scoped to
  the caller — another user's content never appears; empty collections are
  emitted as `[]`, never `null`). `POST /api/profile/deactivate` is a
  self-service account deactivation that sets the account to `disabled` and
  revokes every active session, guarded so the last active instance admin
  cannot orphan the instance (409). All four routes require an authenticated
  bearer session and are scoped to the caller's own user id. A new additive
  `user_preferences` table backs the typed preference document.

- Self-service hard account deletion (GDPR right-to-erasure).
  `POST /api/profile/delete` irreversibly erases the authenticated caller's own
  account using an anonymize-tombstone model, all inside one serializable
  transaction: the `users` row is KEPT but anonymized (`status=deleted`,
  `display_name` set to `Deleted user`, and `email` / `avatar_url` /
  `avatar_asset_ref` set NULL) so foreign-key references to it stay valid, while
  every per-user content row is deleted — ratings, reviews, reading status, push
  subscriptions, device registrations, notification read/hidden state,
  recommendation dismissals, preferences, personal recommendations, external
  identities (so the deleted user can no longer authenticate via OIDC),
  sessions, and the caller's instance-admin grant. Invitation rows are KEPT
  (their `created_by`/`redeemed_by` foreign keys now point at the PII-free
  tombstone), but the residual personal data on them — `target_email` on the
  invitations the caller REDEEMED, which holds the caller's own email — is set
  NULL; invitations the caller CREATED for other people and pending targeted
  invitations are left untouched. The route requires an
  authenticated bearer session, is scoped to the caller's own user id, is
  idempotent (a second call is a no-op), and is guarded so the last active
  instance admin cannot orphan the instance (409); on success it returns 204 No
  Content and the caller's sessions are revoked so the bearer can no longer
  authenticate. This action is IRREVERSIBLE. No database migration is required —
  the existing `users.status` CHECK already permits `deleted` and all target
  columns already exist.

### Changed

- CI Postgres coverage expanded: the `postgres-migrations` job's repository
  contract allowlist is now derived from the `internal/db` test set by a Go
  generator (`cmd/generate-postgres-contract-step`) instead of a hand-copied
  regex, closing a coverage gap where nine repository contract tests
  (deactivate/session-revoke, identity bootstrap backfill and atomic invitation
  redemption, legacy push-device ownership recovery, notification delivery
  preferences, session refresh, user-content list-all, user preferences, and
  legacy userless push-device claim) ran only their SQLite leg and never
  executed against Postgres in CI. They now run against Postgres on every CI
  event. The allowlist auto-heals on commit and is verified by
  `make lint-postgres-contract-step-mirror`.
- CI test cadence: race detection and coverage profiling moved off the
  PR/push/merge_group hot path. The required `test-backend` job in
  `.github/workflows/ci.yml` now runs without `-race` and without
  `-coverprofile`, cutting the Ubuntu leg of that job from ~25 minutes
  (race detector ~10x CPU + atomic-mode coverage tax combined to drive
  per-package wall times of internal/db 908s, internal/api 876s,
  internal/services 418s on baseline run 26410873805) toward the Windows
  baseline (~6m44s for the same suite). Coverage now runs in a sibling
  `test-backend-coverage` job (ubuntu-latest, no `-race`, with
  `-coverprofile` + `scripts/check-coverage.sh`), in parallel with
  `test-backend`, so the coverage gate is preserved on every PR. Race
  detection moves to a new `.github/workflows/ci-nightly-race.yml`
  workflow (schedule at 08:17 UTC daily plus `workflow_dispatch`, ubuntu +
  macos matrix, `-race -coverprofile`), so concurrency regressions are
  still caught before release. The new `test-backend-coverage` job is
  part of the `CI Success` required check (`ci-success.needs`), so a
  failing coverage gate still blocks merge. Documented as
  `.llm/context.md` rule 53 and enforced by
  `scripts/check-ci-workflow-guards.mjs` + `.test.mjs` (the PR-path
  `test-backend` MUST NOT pass `-race` or `-coverprofile`; the coverage
  job MUST exist with the expected shape; the nightly workflow MUST
  exist and run `-race`).

- The production `docker/docker-compose.yml` now stores the lit-ledger app's
  data (the SQLite database) in the `app-data` Docker named volume instead of
  bind-mounting the host `./data` directory at `/app/data`. Docker seeds the
  fresh volume from the image's `/app/data` directory, which is owned by the
  non-root `appuser`, so the volume is writable out of the box with zero
  operator configuration. The old host bind required `./data` to be writable by
  the container's `appuser` UID; on a fresh operator host (and in CI) it usually
  was not, so the startup writability self-check failed and the container
  crash-looped. Pre-release users who already ran the old compose should copy
  their existing database into the named volume once with:

  ```bash
  docker run --rm -v lit-ledger_app-data:/app/data -v "$PWD/data":/legacy:ro \
    alpine sh -c 'cp -av /legacy/lit-ledger.db* /app/data/'
  ```

- Notification read state and recommendation dismissals are now per-user. The
  `GET /api/notifications`, `GET /api/notifications/:id`,
  `GET /api/notifications/unread-count`, `PUT /api/notifications/:id/read`,
  `PUT /api/notifications/read-all`, `DELETE /api/notifications/:id`,
  `GET /api/recommendations`, `GET /api/books/:id/recommendations`, and
  `POST /api/recommendations/:id/dismiss` endpoints now compute read/dismiss
  state for the authenticated caller: each account tracks its own read and
  dismissed state, and one user marking a notification read, hiding a
  notification, or dismissing a recommendation no longer changes another user's
  unread count, list, or visibility. Notifications and recommendations
  themselves stay global broadcast rows (per-user targeting/ownership of the
  rows is a later change). Migrations add per-user join tables —
  `notification_read_state`, `notification_hidden_state`, and
  `recommendation_dismissals` — and RETAIN the existing `notifications.is_read` /
  `recommendations.dismissed` columns and indexes. This change is ADDITIVE and
  rolling-deploy compatible — NOT breaking (in deliberate contrast to the
  breaking per-user ratings/reviews/reading-status uniqueness swap below): no
  column or index is dropped, so an old binary that still reads/writes the global
  flags keeps working during a rolling deploy. The global columns are vestigial
  for new reads (the per-user join is authoritative) but are kept for old-binary
  compatibility. Rows flagged read/dismissed at migration time are backfilled to
  the bootstrap admin, and rows flagged before first-admin bootstrap are claimed
  atomically by bootstrap.

- `POST /api/books/:id/recommendations` now requires an instance-admin scoped
  session. Generating stored LLM recommendations replaces global recommendation
  rows for that book/source, so the route is restricted to administrators until
  library-admin permissions exist.

- Web push subscriptions and SNS device registrations are now per-user. The
  `POST /api/push/subscribe`, `POST /api/push/unsubscribe`,
  `GET /api/push/subscriptions`, `POST /api/push/devices`,
  `GET /api/push/devices`, and `DELETE /api/push/devices/:id` endpoints are now
  scoped to the authenticated caller: each account only sees and manages its own
  push subscriptions / devices, and one user can no longer list, unsubscribe, or
  delete another user's registration (a cross-user delete now returns 404).
  System broadcasts (the test-push endpoints) still reach every registration.
  Migrations add a nullable `user_id` column plus a supporting index to
  `push_subscriptions` and `device_registrations`, then install ownership-repair
  triggers for legacy binaries that still insert without `user_id`. This change
  is ADDITIVE and rolling-deploy compatible — NOT breaking: `endpoint` and
  `device_token` stay globally unique and no constraint is dropped. Rows present
  at migration time are backfilled to the bootstrap admin, rows present before
  first-admin bootstrap are claimed atomically by bootstrap, and late old-binary
  inserts after bootstrap are stamped by the new triggers plus a runtime
  repository repair path before per-user list/delete operations.

- Notification push delivery now honors the profile `pushEnabled` preference:
  Web Push and SNS fan-out only enumerate registrations owned by active users
  whose push channel is enabled, while in-app notification rows and SSE
  invalidations remain global broadcast state.

- Self-service account deactivation now disables the account and revokes active
  sessions in one database transaction. Retrying an already-disabled account
  also revokes any stranded active sessions left by an earlier partial failure.

- **BREAKING:** Personal recommendations are now per-user and private. Each
  recommendation is owned by the caller; the per-book and per-contact list
  routes (`GET /api/books/:id/personal-recommendations`,
  `GET /api/contacts/:id/personal-recommendations`) and the by-id get/delete
  routes (`GET`/`DELETE /api/personal-recommendations/:id`) now return only the
  caller's own recommendations, and accessing or deleting another user's
  recommendation returns 404 (the victim row survives). Uniqueness moved from
  `book_id + contact_id` to the per-user `user_id + book_id + contact_id`, so two
  users can each recommend the same book to the same contact. A migration adds a
  nullable `user_id` column to `personal_recommendations` and replaces
  `UNIQUE(book_id, contact_id)` with `UNIQUE(user_id, book_id, contact_id)`. This
  is a breaking schema migration requiring a full stop/start restart — it is NOT
  rolling-deploy safe, because a previously-shipped binary's writes have no
  matching unique index after the swap. Pre-existing single-user rows are
  backfilled to the bootstrap admin on both upgrade orderings: already-
  bootstrapped instances are backfilled by the migration itself (from the
  completed `identity_bootstrap` row), and not-yet-bootstrapped instances are
  backfilled by first-admin bootstrap atomically with account creation. This was
  the last remaining per-user content table.

- **BREAKING:** Ratings, reviews, and reading status are now per-user:
  uniqueness moved from `book_id` to the composite `user_id + book_id`, so two
  users can each hold their own rating/review/reading-status for the same book.
  A migration adds a nullable `user_id` column to `user_ratings`,
  `user_reviews`, and `reading_status` and replaces `UNIQUE(book_id)` with
  `UNIQUE(user_id, book_id)`. This is a breaking schema migration requiring a
  full stop/start restart — it is NOT rolling-deploy safe, because a
  previously-shipped binary's `ON CONFLICT(book_id)` upsert has no matching
  unique index after the swap. Pre-existing single-user rows are backfilled to
  the bootstrap admin on both upgrade orderings: already-bootstrapped instances
  are backfilled by the migration itself (from the completed
  `identity_bootstrap` row), and not-yet-bootstrapped instances are backfilled
  by first-admin bootstrap atomically with account creation.

- OIDC auth states are now deleted the instant they are consumed, and the
  `oidc_auth_states` schema no longer carries an unused consumed marker or
  index. The callback path uses `DELETE ... RETURNING`, so a single-use PKCE
  code verifier no longer lingers in the database after login. One-use replay
  semantics are unchanged: a replayed callback finds no row and fails
  unauthorized.

- Consolidated OIDC URL validation into `internal/oidcurl`; deduplicated
  the loopback-host helper across `internal/config` and
  `internal/services`; symmetric trailing-slash normalization in the
  discovery-document issuer check; literal
  `services.ValidationError.Message` values for OIDC issuer validation
  paths (operator diagnostics moved to `Detail`);
  `validateOIDCProviderIdentity` now returns the normalized identity so
  the caller no longer double-normalizes the email.

- Background services (identity cleanup sweeper, enrichment job worker,
  Calibre + source schedulers) now thread the lifecycle context through
  their worker/tick roots via `context.WithoutCancel` instead of dropping
  it with a bare `context.Background()`: any observability values carried
  on that context propagate into the work, and the workers stay immune to
  its cancellation so `Stop()` / scheduler `Shutdown()` remains the sole
  terminator.

- Bump `grafana/otel-lgtm` from 0.27.1 to 0.28.0 in the production
  Compose stack.

### Fixed

- OIDC start state IP attribution now honors trusted-proxy configuration, and
  unchanged `PUT /api/library-memberships` requests are true no-ops that
  preserve the current grantor and do not create duplicate membership audit
  rows. Revoking a membership now records the revoking admin in audit while
  preserving `grantedByUserId` as the admin who granted the current role.
- Postgres audit-event migration trigger function now returns `NULL` after its
  append-only rejection exception, and a DB contract test requires every
  Postgres PL/pgSQL trigger function migration to end with `RETURN NEW`,
  `RETURN OLD`, or `RETURN NULL`.
- Web tabs and dialogs now keep ARIA ID references valid, tabs preserve
  inactive panel state, menus and non-modal popovers dismiss on outside pointer
  interactions without stealing the clicked target's focus/click, and toasts,
  banners, and dialog descriptions avoid rendering rich React content inside
  paragraph elements.
- Toasts, banners, linked list rows, and filesystem dialogs now preserve
  renderable falsy content such as `0` and explicitly empty descriptions, with
  a frontend ESLint guard preventing future ReactNode truthiness regressions.
- The setup wizard now blocks Calibre and step-navigation advancement when
  persisting setup progress fails, surfacing the backend error instead of
  silently leaving saved wizard state inconsistent.
- Mobile sidebar navigation now closes the drawer without refocusing the menu
  trigger; route-changing actions move focus to the page content while explicit
  dismissals still restore trigger focus.
- Calibre metadata and ebook folder watchers now drain already queued file
  events before firing debounced callbacks, preventing duplicate callbacks for
  one rapid write burst when coverage or host load delays event handling.
- Activity, bulk-enrichment, and shared library-admin authorization now
  normalize legacy zero-valued library IDs to the default library on read, so
  default-library admins do not lose visibility through direct resource checks
  or membership-scoped SQL filters; the activity stream also has HTTP-level
  coverage that unauthenticated callers get a clean JSON 401 before any SSE
  bytes are written.
- Calibre metadata and ebook folder watchers now treat a capped queued-event
  drain as inconclusive and extend the debounce window instead of firing early,
  preventing duplicate callbacks when a relevant filesystem event is queued
  behind heavy unrelated noise.
- Ebook-sync webhook and folder-watch ingests now create the linked catalog book
  in the same library as the sync event, so non-default library ingests no
  longer show completed events in one library while the new title appears in
  the default catalog.
- Library-admin source-config listings and explicit bulk-enrichment book-id
  filters now batch caller-sized ID sets, avoiding database parameter-limit
  failures while preserving deterministic ordering.
- Book, source-config, import-history, and Calibre-library update paths now
  preserve existing library ownership when an in-memory update model leaves the
  ownership field unset, import-history updates preserve the current source
  when the update model leaves it blank, and book updates likewise preserve the
  existing source and media type when those fields are unset instead of silently
  reattributing the row to `manual` or downgrading it to `unknown`.
- Metadata-source replacement now derives every inserted child row's `book_id`
  from the parent argument, so stale child payloads cannot attach replacement
  rows to a different book.
- CI/dev reliability checks no longer fail on an empty-but-created Windows npm
  marker file, a stale import-history helper, or an undocumented Calibre book
  library ownership mapping decision; the Windows marker failure path now emits
  marker, process, PATH, and command-resolution diagnostics.
- Web and mobile OIDC callback screens now wait for both `code` and `state`
  query params before locking the one-use exchange guard, so a first render
  with incomplete router params can still complete sign-in after the params
  hydrate on the same screen.
- The dev launcher scripts are more reliable on a cold start. On Windows,
  `scripts/dev.ps1` no longer aborts the frontend launch with
  `%1 is not a valid Win32 application`: npm and other `.cmd`/`.bat`/
  extensionless commands are now invoked through `cmd.exe` instead of being
  handed directly to `Start-Process`, which made Windows try to execute the
  extensionless npm shim as a native binary. On both `scripts/dev.ps1` and
  `scripts/dev.sh`, the Go backend is now compiled in a bounded build step that
  runs to completion before the timed health wait, so a cold compile of the
  native dependencies (modernc.org/libc) is no longer charged against the
  readiness timeout and no longer makes startup time out spuriously.
- Bearer-session refresh and self-service account deactivation now transparently
  retry transient Postgres serialization failures (SQLSTATE 40001) instead of
  surfacing them as 500 errors, so a routine session refresh or deactivation no
  longer fails spuriously under concurrent write contention.
- Parent-scoped child routes now distinguish missing parents from empty child
  collections. Unknown books or contacts now return 404 for book loan history,
  formats, relationships, recommendation, discovery-cache, metadata-source, and
  personal-recommendation lists, while existing parents with no child rows still
  return successful empty collections.
- The required **CI Success** gate can no longer be laundered into a false
  green by a trivial pull-request edit. The CI workflow previously triggered on
  `pull_request: edited` and every job (the gate included) carried a job-level
  `if` that was false on a title/body edit; because GitHub treats a skipped
  required check as passing and the latest run on a commit wins, an edit emitted
  a skipped `CI Success` that overrode a real failing or pending result, so a PR
  could appear green and mergeable while CI was actually red. The `edited`
  trigger is removed, the gate now runs under `if: ${{ always() }}` so a failed
  dependency keeps the gate red, and no job may carry a pull-request-falsifiable
  `if` (enforced by `scripts/check-ci-workflow-guards.mjs`, whose policy is now
  inverted to forbid the old pattern). The base-branch-retarget edge case now
  degrades to "blocked until the next push" (safe) instead of a false green.
  Live ruleset-drift detection moved out of the PR gate into the scheduled
  `Ruleset Drift` workflow, because a pull-request or fork `GITHUB_TOKEN` cannot
  reliably read the base repository's rulesets and was making the gate red on
  fork PRs (which the edit-skip then laundered to green); it now runs on push to
  `main`, daily, and on demand where the token can actually read rulesets.
- The in-memory metadata cache now stops its periodic cleanup goroutine
  cleanly on server shutdown. Previously the cleanup goroutine was launched
  fire-and-forget with no stop mechanism, so it ran for the process lifetime
  and leaked one goroutine per router built (most visible to the test suite,
  where every router build accumulated a permanently-running goroutine). The
  cache now exposes an idempotent `Stop()`, the server releases it (plus the
  OpenLibrary rate-limit ticker) at the process boundary, and a goroutine-leak
  regression gate guards against reintroduction.
- Per-user push/device repository reads now avoid steady-state ownership-repair
  writes when no legacy `user_id IS NULL` rows remain, and bootstrap-admin
  `user_id` migration backfills now skip entirely until first-admin bootstrap is
  present instead of rewriting NULL-owner rows back to NULL.
- Auth flows now preserve the full attempted route, including query string
  and hash, across bootstrap, invitation redemption, and OIDC redirects.
- Frontend bearer-session retries now normalize all `HeadersInit` forms and
  prefer a newer cross-tab-adopted token before refreshing, preventing stale
  authorization headers on 401 retry.
- OIDC provider identity failures no longer surface provider claims as
  client request-field validation errors: malformed provider `email` claims
  now fail the callback as unauthorized, and missing server-side redirect
  configuration reports OIDC as unavailable instead of blaming `redirectUri`.
  Legacy validation fields from core CRUD services were also aligned to
  lower-camel request names.
- OIDC discovery-document endpoint URLs that carry surrounding whitespace
  are now normalized to the validated form before use, so a provider whose
  `authorization_endpoint` / `token_endpoint` / `jwks_uri` is space-padded
  no longer makes login fail at request-construction time.
- OIDC login is now resilient to a single malformed key in a provider's
  JWKS document: a key with an undecodable modulus/exponent is logged and
  skipped instead of aborting every login. Login still fails closed when no
  usable RSA key remains.
- Hardened RSA public-exponent parsing for OIDC JWKS keys: the exponent is
  now validated as an odd integer in the range [3, MaxInt32] and rejected
  if it is too large to represent, so a key with an out-of-range or
  even-byte-encoded exponent can no longer yield a wrong-but-positive value
  via silent truncation.
- OIDC id_token signing keys whose RSA modulus is zero/empty or below 2048
  bits are now rejected as cryptographically weak (the modulus is validated
  symmetrically with the exponent). A weak key is logged and skipped; login
  still fails closed only when no usable RSA key remains.
- `GET /api/auth/oidc/start` no longer persists an orphaned auth-state row
  (holding an unusable PKCE verifier) when building the provider
  authorization URL fails; the row is created only after the URL succeeds.
- OIDC callback and recovery-session auth failures now return unauthorized
  instead of leaking missing/deleted user rows as not-found responses; shared
  auth user lookup logic keeps bearer, OIDC, and recovery flows aligned.
- Targeted invitation redemption now rejects a caller-supplied `email` that
  does not normalize to the invitation's stored `targetEmail`, returning a
  client-safe validation error before creating the user or consuming the invite.
  Open/label-only invitations can still supply an email during redemption.
- Bootstrap and invitation-redemption rate limiters now route their bucket
  key through the handler's reverse-proxy configuration
  (`TrustProxyHeaders` + `TrustedProxyCIDRs`) instead of hardcoding
  `false, nil`. Behind a reverse proxy the prior shape collapsed every
  real client onto the proxy's `RemoteAddr`, effectively throttling the
  whole deployment to one redemption per cooldown window. Recovery stays
  loopback-only and continues to reject forwarded-client headers.
- Bootstrap rate limiter refunds the per-bucket cooldown entry on
  validation failures (malformed JSON or service-layer `ValidationError`)
  so a legitimate operator who fat-fingers their first attempt is not
  throttled on the corrected retry inside the cooldown window. Successful
  bootstrap, singleton-already-completed, and unexpected internal failures
  all keep the cooldown so a real flood remains bounded.
- Invitation redemption now distinguishes transient DB failures from
  "already redeemed" when the guarded UPDATE loses the concurrency race.
  Pre-fix, any error from the post-guard re-fetch was collapsed to HTTP
  409, which told users their invitation was consumed when really the
  database hiccuped. Post-fix, a non-`ErrNotFound` re-fetch error
  propagates wrapped (`classify redemption guard failure: %w`) so
  operators see a 500 with the real failure in logs, and `ErrNotFound`
  on the re-fetch defaults to `ErrInvitationGone`. OpenAPI now documents
  500 on `/api/auth/invitations/redeem`.
- Rate limiters now bucket clients through a canonical bucket-key helper
  (`rateLimitBucketKey`) so loopback families (`127.0.0.1`, `::1`,
  `::ffff:127.0.0.1`, any `127/8` alias) collapse to one shared bucket
  and public IPv6 callers are grouped by `/64`. The recovery-session
  limiter previously bucketed by the raw remote IP string, which let a
  local attacker alternate between `127.0.0.1` and `[::1]` to double the
  allowed attempt rate during the cooldown window. The config-reset
  limiter's home-rolled identifier (which also mis-handled `[::1]:port`)
  is removed in favor of the shared helper. Audit-log IP fields keep
  using the real client address. Operator note: 429 log lines now show
  `identifier="loopback"`, `identifier="203.0.113.42"`,
  `identifier="2001:db8::/64"`, or `identifier="unparsed:<raw>"` instead
  of raw IPs, so existing log-grep tooling should be updated.
- Auth handlers now reuse the bearer principal established by the route
  middleware instead of re-authenticating inside each handler, invitation
  validation now reports invalid `targetEmail` values against the
  client-facing field name, and identity service outputs no longer carry
  session or invitation token verifier hashes across API boundaries. The
  stale raw-token `IdentityService.Logout` wrapper was removed, with contract
  coverage to keep bearer re-authentication centralized in route middleware.
- Admin-scoped API routes now require an admin-scoped bearer principal in
  the central route authentication middleware. Routes classified as
  `admin-scoped` in `docs/permissions/route-classification.yaml`, including
  operator config, dependency, filesystem, observability, backup, import, sync,
  source-config, and enrichment-job surfaces, fail closed to `instance_admin`
  until library-admin principals are implemented.
- First-admin bootstrap OpenAPI schema now describes the closed response
  payload as a flat object instead of extending a closed principal schema via
  `allOf`, and contract coverage now rejects future `allOf` extensions of
  `additionalProperties: false` object schemas.
- Production and standalone dependency Compose files now resolve repository
  bind mounts through `LIT_LEDGER_REPO_ROOT` with compose-file-relative
  fallbacks instead of `${PWD}`-only mounts. This keeps
  `docker compose -f docker/docker-compose.yml ...` and the supervisor socket
  integration test from mounting a package subdirectory as `/host-repo`, which
  made the `lit-ledger-dep-state-init` sidecar fail before the supervisor
  could start. The integration test also exports the resolved repo root and
  now dumps compose/container state plus logs on compose startup failures.
- Calibre and Ollama image pins now match across the supervisor defaults,
  compose env defaults, standalone dependency compose services, and the
  supervisor image baked ENV defaults (`linuxserver/calibre:9.8.0` and
  `ollama/ollama:0.24.0`), restoring the auto-host/manual-dependency tag
  consistency contract after the compose-only Dependabot bump.

### Security

- Consume OIDC callback state before exchanging authorization codes so expiry
  cleanup and clock ticks cannot invalidate a login after the identity provider
  has redeemed the one-time code. Recovery-session failure audits now record the
  transport remote address explicitly, preserving the endpoint's forwarded-header
  rejection boundary even when trusted-proxy audit attribution is enabled.

- Bumped `github.com/golang-jwt/jwt/v5` from v5.2.1 to v5.2.3 to resolve
  GO-2025-3553 (excessive memory allocation during JWT header parsing), which
  govulncheck flagged as a reachable/called vulnerability. No API or behavior
  change; resolves the failing `Vulnerability Scan (govulncheck)` CI job.

### Added

- Web session/auth flow: the web app now signs users in and keeps them signed
  in. A new public `GET /api/auth/status` endpoint reports whether first-admin
  bootstrap is still required and whether OIDC login is configured, so the app
  routes a fresh install to a first-admin setup form and a returning user to
  OIDC sign-in. An auth context persists the bearer token in `localStorage`,
  validates it on load, attaches it to all API calls, and transparently rotates
  it (single-flight refresh) before expiry and on a `401`; a failed or reused
  refresh fails closed to a full sign-out. Unauthenticated visitors are routed
  to `/login`; `/auth/callback` completes OIDC login and `/invite` redeems an
  invitation, each starting a session. The signed-in app now shows the current
  account and a sign-out control. OpenAPI and the generated TypeScript client
  include the new `getAuthStatus` operation.

- Bearer-session refresh: new authenticated endpoint
  `POST /api/auth/session/refresh` rotates the caller's session. It revokes the
  current session and issues a fresh token with a sliding expiry capped at the
  session's absolute lifetime, all inside one repository transaction. The
  previous token is invalid immediately on success, so clients must
  single-flight refresh and swap the stored token before issuing further
  requests; replaying the superseded token triggers reuse detection and
  collapses the entire rotation family (forcing a full re-auth). Recovery and
  legacy sessions are non-refreshable and return HTTP 403; missing/expired
  sessions and sessions past their absolute lifetime return HTTP 401; the
  endpoint is rate-limited per authenticated user (HTTP 429). OpenAPI and the
  generated TypeScript client (plus the `refreshSession` web adapter) now
  include the refresh DTOs.

- Bounded retention for the ephemeral identity tables. A background sweeper
  runs at process startup (and hourly thereafter) to auto-purge expired or
  abandoned OIDC auth states immediately, and terminal (revoked/expired)
  sessions plus terminal (redeemed/revoked/expired) invitations once they
  pass a 30-day audit-retention window. Active sessions and pending/active
  invitations are never touched. No new configuration or migration is
  required.

- Phase 4 OIDC backend login: deployments can configure an issuer, client ID,
  client secret, redirect URL, and scopes, then expose
  `GET /api/auth/oidc/start` and `POST /api/auth/oidc/callback`. Start creates
  one-use state, nonce, and PKCE verifier records; callback consumes state
  once, exchanges the authorization code with PKCE, verifies the provider ID
  token against discovery/JWKS metadata, and mints a bearer session only for an
  existing bound issuer+subject identity. Unknown OIDC subjects fail closed
  instead of auto-provisioning users, email remains mutable profile/contact
  metadata, OIDC endpoints must be HTTPS except loopback development URLs, and
  start/callback are independently rate-limited through the proxy-aware
  canonical client bucket helper. OpenAPI and the generated TypeScript client
  now include the OIDC start/callback DTOs.
- Phase 4 invitation redemption: new public endpoint
  `POST /api/auth/invitations/redeem` consumes a one-time invitation token
  and materializes the invited account inside a single repository transaction.
  The guarded `UPDATE invitations ... WHERE redeemed_at IS NULL AND revoked_at IS NULL AND expires_at > ?`
  is the single source of truth for redemption uniqueness, so concurrent
  redeemers collapse to one winner; the loser's user/session/admin inserts
  are rolled back. Expired and revoked invitations return HTTP 410, already-
  redeemed invitations return HTTP 409, unknown/missing tokens return HTTP
  401, `instance_admin` invitations grant the new account `InstanceAdmin`
  alongside the materialized user row, and library-role invitations now bind
  the invitee to the referenced `library:<id>` membership atomically. OpenAPI,
  the route-classification fixture, and the route authentication middleware
  now treat the redeem endpoint as public because the invitation token is
  itself the credential.
- Bootstrap and invitation-redemption endpoints are now rate-limited per
  canonical client identifier via the shared `requestRateLimitIdentifier`
  bucket key, so loopback aliases (`127.0.0.1`, `::1`,
  `::ffff:127.0.0.1`) and IPv6 `/64` neighbours share one cooldown window
  and an attacker cannot multiply the attempt budget by alternating
  address families. 429 responses use the canonical `"too many requests"`
  literal.

- Phase 4 invitation management: instance admins can now create, list, and
  revoke invitations through bearer-gated auth endpoints. Create returns the
  raw invitation token only once, list/revoke never expose token hashes, library
  roles require a `libraryScope`, `instance_admin` invites reject
  `libraryScope`, and OpenAPI plus the generated TypeScript client now model
  invitation DTOs and typed list pagination.
- Phase 4 emergency recovery sessions: operators can set `RECOVERY_TOKEN`
  and call `POST /api/auth/recovery-session` from a direct loopback source
  with `X-Recovery-Token` to mint a short-lived bearer session for an
  existing active instance admin. Missing config, missing/invalid tokens,
  forwarded client headers, non-loopback callers, rate-limited retries, and
  missing active admins fail without exposing token hashes. The generated API
  client now models the required recovery header, CORS allows it for local
  development origins, and the recovery runbook documents mandatory public
  reverse-proxy deny rules.
- Phase 4 identity foundation and first-admin bootstrap: new SQLite and
  Postgres migrations add `users`, `instance_admins`,
  `identity_bootstrap`, `external_identities`, `sessions`, and
  `invitations`, with canonical `sha256:<64 lowercase hex>` verifier
  storage enforced for both session and invitation tokens at the repository
  and DB CHECK-constraint boundaries. New auth routes
  `POST /api/auth/bootstrap`, `GET /api/auth/me`, and
  `POST /api/auth/logout` are documented in OpenAPI and generated into the
  TypeScript API client. Bootstrap creates exactly one initial
  `instance_admin`, returns a one-time raw bearer session token, rejects
  later bootstrap attempts with conflict before body parsing, and never
  serializes token hashes. Bearer-session `me` and logout flows reject
  missing, expired, revoked, and disabled-user sessions. OIDC invite binding,
  library-scope invite membership binding, and frontend session flows remain
  deferred.
- Editions repository persistence now participates in the Phase 3 dual-DB
  portability contract: `EditionsRepository` routes every CRUD SQL template
  through the selected dialect's placeholder rewriter, swaps `Create` from
  `LastInsertId` (unsupported by lib/pq) to portable
  `INSERT ... RETURNING id`, and replaces the previous SQLite-only
  `INSERT OR IGNORE` upsert with portable
  `INSERT ... ON CONFLICT (book_id, source_id, COALESCE(NULLIF(TRIM(format),
''), 'other')) WHERE source_id IS NOT NULL DO NOTHING RETURNING id`
  plus a fallback SELECT keyed on the same canonical expression so the row
  resolves correctly when `DO NOTHING` suppresses the RETURNING row. The
  conflict target restates migration 022's partial UNIQUE index expression
  (and its WHERE predicate) so both SQLite (≥ 3.24 for ON CONFLICT, ≥ 3.35
  for RETURNING) and Postgres can infer the partial index. The
  corresponding `editions.go INSERT OR IGNORE` entry is REMOVED from
  `sqliteOnlyQueryAllowList` in
  `internal/db/sqlite_only_query_contract_test.go`; the contract test now
  fires if any new SQLite-only construct re-enters the repository. CI runs
  `TestEditionsRepositoryContract` against the live Postgres service
  alongside the existing repository contracts. The new contract adds
  distinctive rigor checks: validation rejection of empty / whitespace-only
  `source_id` on both `Create` and `UpsertByBookSourceFormat` (closing the
  loophole where an empty source landed outside the partial UNIQUE index
  filter and defeated idempotency), format canonicalization across
  `""` / `"   "` / `"other"` all resolving to the same edition id via the
  `COALESCE(NULLIF(TRIM(format), ''), 'other')` expression, the
  "edition identity is fixed at first write" contract pinned by a same-key
  upsert with different `IsPhysical` / `ExternalID` / `CreatedAt` followed
  by a re-fetch that asserts the FIRST write's values survive, raw-SQL
  `NULL` probes on `external_id` that pin both branches of the
  empty/whitespace-only → NULL write (a regression to `""` would still
  pass a Go-level field comparison via `sql.NullString`), `Create`
  duplicate-tuple rejection that pins the "Create is not an upsert"
  contract, an injected NULL-`created_at` row that verifies the
  `ORDER BY created_at ASC, id ASC` documented sort behavior, and decoy
  isolation that survives every `DeleteByBookAndSource` on the contract
  book.
- Loan repository persistence now participates in the Phase 3 dual-DB
  portability contract: `LoanRepository` routes every CRUD SQL template
  through the selected dialect's placeholder rewriter (including the
  `ListActive` count + page queries inside the read-only snapshot
  transaction and the `Return` UPDATE + EXISTS probe) and swaps `Create`
  from `LastInsertId` (unsupported by lib/pq) to portable
  `INSERT ... RETURNING id`. The dynamic `LIMIT ? OFFSET ?` clause on
  `ListActive` is rewritten through the dialect after concatenation so both
  page and count paths bind through `$N` on Postgres. CI runs
  `TestLoanRepositoryContract` against the live Postgres service alongside
  the existing repository contracts. The new contract adds distinctive
  rigor checks: raw-SQL `NULL` probes for `expected_return_date` /
  `actual_return_date` / `notes` that pin both branches of
  `nullUnixTime` / `nullString` (a regression to `NULL` → `0` or `""`
  would still pass a Go-level field comparison via
  `sql.NullInt64` / `sql.NullString`), baseline-delta isolation across
  `ListActive` against a non-contract decoy loan, and explicit
  `Return` already-returned vs. missing branches distinguished by
  `ErrAlreadyReturned` vs. `ErrNotFound` via the EXISTS probe that fires
  when the UPDATE affects 0 rows.
- Book format and recommendation repository persistence now participate in
  the Phase 3 dual-DB portability contract: `BookFormatRepository` routes
  every SQL template through the selected dialect's placeholder rewriter
  (including the `Replace` transaction's `DELETE` and the prepared bulk
  `INSERT` template that feeds `tx.PrepareContext`), and
  `RecommendationRepository` routes CRUD plus the dynamically-built
  `ListByBookID` `includeDismissed` branch and the `ListRecent`
  `countQuery` / `listQuery` with optional source filter through the
  rewriter, swapping `Create` from `LastInsertId` (unsupported by lib/pq)
  to portable `INSERT ... RETURNING id`. CI runs
  `TestBookFormatRepositoryContract` and
  `TestRecommendationRepositoryContract` against the live Postgres
  service alongside the existing repository contracts. The new contracts
  add a transaction-rollback assertion on a duplicate-format `Replace`
  (prior state survives re-fetch), an atomic-swap regression check that
  prior format IDs are not reused on a second `Replace` (so old rows must
  be deleted, not updated in place), the "0 means size unknown" sentinel
  plus empty `RelativePath` round-trip, baseline-delta `ListRecent`
  isolation against a non-contract decoy, and the documented
  zero-rows-affected behavior of `DeleteByBookID` /
  `DeleteByBookIDAndSource` on missing IDs.
- Device registration and notification repository persistence now participate
  in the Phase 3 dual-DB portability contract:
  `DeviceRegistrationRepository` and `NotificationRepository` route all CRUD
  SQL through the selected dialect's placeholder rewriter and use portable
  `INSERT ... RETURNING id` (replacing `LastInsertId`, which lib/pq does not
  support). The `NotificationRepository.List` `countQuery` and `query` are
  rewritten after the dynamic `unreadOnly` branch is concatenated, so both
  page and count paths bind through `$N` on Postgres. CI runs
  `TestDeviceRegistrationRepositoryContract` and
  `TestNotificationRepositoryContract` against the live Postgres service
  alongside the existing repository contracts. The new contracts add a
  deterministic past-`updated_at` injector for the device-registration update
  path (proving the DB write actually advances `updated_at` rather than
  relying on a tautological in-memory comparison) and a deterministic
  `created_at` injector for `DeleteOlderThan` that asserts exactly one row was
  deleted plus full-field re-assertion of every survivor (so an accidental
  `DELETE → UPDATE` regression cannot pass a presence-only check).
- Contact, push subscription, and import history repository persistence now
  participate in the Phase 3 dual-DB portability contract:
  `ContactRepository`, `PushSubscriptionRepository`, and
  `ImportHistoryRepository` use dialect-aware placeholders and portable
  `INSERT ... RETURNING id`, and CI runs `TestContactRepositoryContract`,
  `TestPushSubscriptionRepositoryContract`, and
  `TestImportHistoryRepositoryContract` against the live Postgres service
  alongside the existing repository contracts.
- Embedding repository persistence now participates in the Phase 3 dual-DB
  portability contract: `EmbeddingRepository` uses dialect-aware placeholders
  for upsert/get/list/count/delete SQL, and CI runs
  `TestEmbeddingRepositoryContract` against the live Postgres service alongside
  the existing repository contracts.
- Tag repository CRUD now participates in the Phase 3 dual-DB portability
  contract: `TagRepository` uses dialect-aware placeholders and portable
  `INSERT ... RETURNING id`, while CI runs the author, tag, category, and
  config repository contracts against its live Postgres service.
- CI now provisions an explicit `postgres:17-alpine` service and runs the live
  Phase 3 migration-up coverage plus repository contracts automatically via
  `TestPostgresMigrationUpWithDSN`, `TestAuthorRepositoryContract`,
  `TestTagRepositoryContract`, `TestCategoryRepositoryContract`,
  `TestConfigRepositoryContract`, `TestEmbeddingRepositoryContract`,
  `TestContactRepositoryContract`,
  `TestPushSubscriptionRepositoryContract`,
  `TestImportHistoryRepositoryContract`,
  `TestDeviceRegistrationRepositoryContract`,
  `TestNotificationRepositoryContract`,
  `TestBookFormatRepositoryContract`,
  `TestRecommendationRepositoryContract`, and
  `TestLoanRepositoryContract`, so the dedicated Postgres migration
  stream must create the fresh schema and repository CRUD must keep working
  against both SQLite and Postgres before build artifacts run.
- Postgres schema baseline for Phase 3 portability:
  `internal/db/migrations/postgres/027_postgres_schema_baseline.sql` now gives
  `RunMigrationsWithDialect(..., dialect.NewPostgres())` a real dedicated
  migration stream for fresh installs through the existing migration-026
  schema, including category seed data, Postgres full-text indexing, and
  Postgres trigger/view equivalents for the current SQLite baseline. Migration
  tests now assert the Postgres stream is discoverable and does not rely on the
  SQLite stream; author CRUD is now covered by the first dual-DB repository
  contract while broader repository SQL remains SQLite-shaped pending the full
  planned harness.
- Postgres book search now stores the catalog document in a generated
  `books.search_vector` column with a GIN index, and the repository search SQL
  computes `plainto_tsquery` once before reusing it for both filtering and
  ranking. Fresh Postgres schemas include the column in the Phase 3 baseline,
  while migration `028_books_search_vector.sql` upgrades schemas that already
  applied migration 027.
- Dialect-aware database migration runner scaffold for Phase 3 portability:
  `RunMigrations` remains the SQLite wrapper, while
  `RunMigrationsWithDialect` selects a per-dialect migration stream, emits
  dialect-specific migration metadata SQL, fails closed on invalid or empty
  dialect streams, and supports an explicit non-transactional migration
  directive for future Postgres operations such as concurrent index creation.
  Migration portability policy now also covers dialect substreams and rejects
  both SQLite-only and Postgres-only syntax from migrations marked portable.
- Release Docker and GoReleaser frontend builds now install from the root npm workspace, build shared packages, and then build the `web` workspace, with release contracts pinning the root lockfile/cache path and forbidding web-local npm install/build paths.
- **Native-dev dep-state ownership drift now auto-heals once before compose bring-up.** `scripts/dev.sh` and `scripts/dev-deps-up.sh` still run the host-side `scripts/dep-state-init.sh` preflight and still fail closed on ambiguity or compose host-path drift, but a native host launch now gets one bounded ownership-repair attempt for the repo-backed dep-state allowlist (`data/calibre-config`, `data/calibre-config/Calibre Library`, `.dev/state/ollama`) before startup aborts. The repair first tries direct host `chmod` on paths already owned by the invoking uid/gid, then falls back to a short-lived Docker helper for that same allowlist only. If the second preflight still fails, launchers now surface the distinct reason `dep-state-autoheal-failed`, doctor can diagnose unwritable repo-backed dep paths even before the supervisor container exists, and the runbook/quick-launch guidance spell out that containerized-dev plus production/standalone flows stay non-mutating.
- **Permanent dep runtime storage contract cutover for Calibre and Ollama.** Supervisor/compose now treat `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` as the only Calibre host-path input, bind it to `/config`, and default it to `data/calibre-config`; the removed `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH` is rejected instead of silently aliased. Ollama now uses explicit `SUPERVISOR_OLLAMA_STORAGE_MODE=bind|volume`, defaulting to repo-local `.dev/state/ollama` in managed dev and named volume `ollama-data` for production/standalone. `scripts/dep-state-init.sh` performs the one-time Calibre migration and Ollama import from legacy paths, writes marker files, and refuses ambiguous dual-populated source/target states so operators must resolve drift deliberately. Runbooks and agent guidance now codify that supervisor specs, compose defaults, and migrations must stay aligned and that third-party runtime caches do not belong in repo-tracked paths by default.
- **Managed dev deps now fail with dep-specific diagnostics and remediations instead of opaque restart loops.** Auto-hosted dependency failures can now route to structured `/api/deps` remediation kinds for missing host binds, missing supervisor socket, runtime-spec incompatibility, unwritable dep data directories, and generic restart-loop symptoms. New runbooks document those recovery paths, and the dependency-autohost / quick-launch troubleshooting guidance now treats compatibility-first container hardening and read-only diagnostics as permanent invariants rather than tribal knowledge.
- **Dev dependency host ports now avoid local Calibre/Ollama conflicts and keep diagnostics actionable.** `scripts/dev.sh --with-deps` and `scripts/dev-deps-up.sh` now validate caller-provided `SUPERVISOR_CALIBRE_HOST_PORT` / `SUPERVISOR_OLLAMA_HOST_PORT` values and, when unset, select free host ports starting at `8181` / `11434` before invoking compose. `OLLAMA_URL` is derived from the selected port, so a host-native Ollama already bound to `127.0.0.1:11434` no longer causes the managed dev Ollama container to fail late or accidentally receives managed-dev traffic. Containerized dev launchers now require `LIT_LEDGER_DOCKER_HOST_REPO_ROOT` so host Docker bind sources are real host paths instead of container-only `/workspaces/...` paths. The supervisor now rejects non-IP `SUPERVISOR_HOST_BIND_IP` values, brackets IPv6 endpoint URLs, reports existing non-running container state through `Status`, pre-pulls before restart-created containers, and preserves the latest health probe detail in reconciler warmup failures (`warmup elapsed before healthy: ...`). Locked in by Bash launcher tests, dev-deps wrapper tests, reconciler diagnostics tests, and supervisor host-endpoint/status tests. Updated `.llm` skills document the dynamic-port and host-root invariants plus the warmup-diagnostic runbook.
- **`testing/synctest` + `pgregory.net/rapid` pilots.** Two small additions that prove the technology works in this repo without committing to a wholesale conversion: (1) `internal/deps/reconciler_test.go::TestReconciler_StopCancelsLoop` is converted from a `time.Sleep(20ms)` + `select { case <-time.After(1s) }` flake-shape pair to a `synctest.Test(t, …)` bubble using `synctest.Wait()` to wait for the supervising goroutine to be durably blocked on its ticker before calling `Stop`. The conversion eliminates two real-clock deadlines and runs deterministically in O(microseconds) regardless of host load. (2) `internal/metadata/querynorm/querynorm_test.go::TestNormalizeForCompare_RapidProperties` adds a `pgregory.net/rapid` (v1.3.0, added to `go.mod`) property test that pins the token-shape invariant (every emitted token is non-empty, lowercase, contains only letters/digits, and contains no Mn combining marks) and the rejoin-idempotence invariant (`NormalizeForCompare(strings.Join(NormalizeForCompare(x), " "))` is element-wise equal to `NormalizeForCompare(x)` modulo nil-vs-empty-slice) over arbitrary unicode strings drawn by `rapid.String()`. Both pilots run under `-race -count=1`. New skill `.llm/skills/synctest-patterns.md` documents when to reach for the bubble vs polling, the conversion recipes for `time.Sleep`+assert and `eventually` loops, and the four common pitfalls (real `time` mixed in, goroutines spawned outside the bubble, network/OS handles, `t.Parallel` interaction). Existing skill `.llm/skills/comprehensive-testing.md` Tier 7 (Property-Based Testing) gains a "Repo-level rapid pilot" pointer plus a "Deterministic timing" pointer to the new synctest skill. Both pilots require Go 1.25+ for `testing/synctest` stable; the repo's `go.mod` now pins `toolchain go1.26.4`.
- **CI test hardening: shuffle, macOS race detector, weekly fuzz smoke.** Three small additions raise the signal-to-noise of the existing test matrix without lengthening green-path runtime: (1) `.github/workflows/ci.yml::test-backend` now runs `go test` with `-shuffle=on -count=1` so order-dependent tests surface immediately; the seed picked by the runtime is logged on the first failing line so a bad order can be reproduced locally with `go test -shuffle=<seed>`. The `-count=1` pair disables the test-result cache so each CI run actually exercises the suite (not the cached pass) and is paired naturally with shuffle so a different order is exercised every run. (2) The `race_flag=(-race)` branch in the same job is extended from `ubuntu-latest` only to also cover `macos-latest`; Windows is intentionally still excluded because enabling `-race` forces `CGO=1` on `windows-amd64` where the runner does not ship a working GCC. (3) New `.github/workflows/fuzz-smoke.yml` runs every Sunday at 04:00 UTC (and on `workflow_dispatch`) and invokes `scripts/run-fuzz-smoke.sh`, which discovers every `func Fuzz<Name>` under `internal/` + `cmd/` via grep and loops `go test -tags fts5 -run='^$' -fuzz=^Fuzz<Name>$ -fuzztime=10s` against each containing package. Discovery is grep-based so adding a new fuzz target is the only step required to be picked up — no allowlist to update. The run does NOT fail-fast: every target gets its budget so one bad target cannot mask the others; failing seed corpora under each package's `testdata/fuzz/<Name>/` are copied into a `fuzz-failures/` directory and uploaded as the `fuzz-failures` artifact (`if: failure()`, `if-no-files-found: ignore`) for triage. The wrapper script ships with `-h/--help`, accepts `-fuzztime=<dur>` for tuning, and exits `0` only when every discovered target completes without a crash. New `make fuzz-smoke` invokes the wrapper at the faster `-fuzztime=5s` for local pre-commit smoke; new `make test-shuffle` runs `go test -tags fts5 -shuffle=on -race -count=1 ./...` mirroring CI for the same reason. Skill `.llm/skills/comprehensive-testing.md` Tier 6 (Fuzz Testing) gets a "Repo-level fuzz smoke" subsection documenting the auto-pickup property and the failure-archive contract.
- **Backend coverage gate matching the frontend ratchet floor.** New `scripts/check-coverage.sh` runs `go tool cover -func=<profile>` against a Go coverage profile and fails non-zero when statement coverage drops below `MIN_COVERAGE_LINES` (default 27.0%, mirroring `web/vitest.config.ts::coverage.thresholds.lines`) or function coverage drops below `MIN_COVERAGE_FUNCTIONS` (default 16.0%, mirroring `coverage.thresholds.functions`). Go's native `cover` tool only reports statement-level coverage so it stands in as the line-coverage proxy. The script emits both a human-readable summary and a machine-parseable trailing line (`coverage.statements=NN.N% threshold=NN.N% status=PASS|FAIL coverage.functions=... overall=PASS|FAIL`). Wired into CI via a new `Backend coverage gate (Linux only)` step in `.github/workflows/ci.yml::test-backend` after the existing coverage artifact upload — Ubuntu only, since CGO/test variability on macOS + Windows artificially lowers the captured coverage. New `make check-coverage` target runs `go test -tags fts5 -coverprofile=/tmp/lit-ledger-coverage.out ./...` (with `|| true` so the gate runs even when individual tests fail) and then invokes the script. Current backend coverage is 65.6% statements / 74.7% functions, so there is comfortable headroom; to ratchet the floor upward, bump `MIN_COVERAGE_LINES` / `MIN_COVERAGE_FUNCTIONS` in the Makefile target and the CI step (typically only after the actual coverage exceeds the new floor by 2-3 percentage points so a single deleted test does not flip the gate red).
- Optional `make check-nil` target invoking nilaway as advisory static analysis for nil-pointer flow detection. Not CI-gated due to high false-positive rate in test fixtures and `http.NewRequest`-style stdlib helpers; intended for risky-change spot checks. Documented in `.llm/skills/validate-before-commit.md` under Go Code Changed.
- **Activity drill-down page at `/activity/:kind/:id` showing logs, spans, events filtered by activity correlation.** New `web/src/pages/ActivityDetail.tsx` (mounted in `web/src/App.tsx`) renders a header (activity title + status + progress bar resolved by joining the route on the `/api/activity` snapshot) and three tabs (Logs / Spans / Events) backed by `useQuery` against `/api/otel/{logs,spans,events}?activityKind=<kind>&activityId=<id>`. Each tab uses a 2 s `refetchInterval` while the activity is in flight (status not in `completed`/`failed`/`cancelled`); polling stops once the activity terminates or vanishes from the snapshot. Empty/loading/error states render via the existing observability primitives. `web/src/components/JobsPanel.tsx` wraps every row's title block in a `<Link to={`/activity/${entry.type}/${entry.id}`}>` so clicking any in-flight activity row navigates to its drill-down. Locked in by `web/src/pages/__tests__/ActivityDetail.test.tsx` (5 cases: filter param shape across all three tabs; resolved title; synthetic title fallback; empty state; record rendering) and the new "links each row to /activity/:kind/:id for drill-down" case in `web/src/components/__tests__/JobsPanel.test.tsx`.
- **OTel attribute correlation `lit_ledger.activity.kind` + `lit_ledger.activity.id` on logs/spans emitted within long-running activities.** New `internal/observability/activity_attrs.go` declares the canonical attribute keys plus the `WithActivity` / `ActivityFromContext` context primitives (owned by observability so the slog handler shim and API filter don't cycle through services). New slog handler shim `internal/observability/activity_slog_handler.go` wraps the otelslog bridge so any log record emitted under a `WithActivity`-tagged ctx automatically picks up both attributes; pass-through when no ref is present. New `services.StartActivitySpan(ctx, tracer, name)` helper (`internal/services/activity_context.go`) tags spans with the same attribute pair. Producer-side wrappers added at: `EnrichmentJobService.runJob` (kind=`enrichment_job`, id=jobID) wraps before the per-book worker fan-out; `CalibreSyncService.runSync` (kind=`calibre_sync`, id=syncLogID) wraps the background context; `MegaBackupService.RunBackup` + `runBackupAsync` (kind=`mega_backup`, id=recordID) wrap immediately after the history record is created; `deps.Reconciler.reconcile` (kind=`dep`, id=depID) wraps before every `EnsureRunning` / `HealthCheck` call. Locked in by `internal/observability/activity_slog_handler_test.go` (5 cases covering attrs added, pass-through, partial ref no-op, WithAttrs preservation, ctx round-trip), `internal/services/enrichment_apply_activity_attrs_test.go` (per-book ctx carries ref end-to-end), `internal/services/{calibre_sync,backup}_activity_attrs_test.go` (kind+id literal contracts pinned with the route literals the frontend uses), and `internal/deps/dep_activity_attrs_test.go` (every `EnsureRunning` + `HealthCheck` invocation receives a ref-tagged ctx).
- **OTel API filter `?activityKind=&activityId=` on `/api/otel/{logs,spans,events}`.** `internal/api/otel.go` adds `parseActivityFilter`, `spanMatchesActivity`, `logMatchesActivity`, and `eventDTOMatchesActivity` so the three handlers narrow ring-buffer reads to records carrying the matching `lit_ledger.activity.{kind,id}` attribute pair. Both query params must be set for the filter to apply; a half-set filter (kind only or id only) is treated as no-filter so the call site can build the filter incrementally. The Events handler also derives a synthetic Attributes pair from the (ResourceType, ResourceID) pair when the resource itself is an activity-shaped one (`enrichment_job`/`calibre_sync`/`mega_backup`/`dep`/`schedule`), so the same wire shape powers the drill-down's Events tab. The new optional `EventDTO.Attributes` field surfaces it on the wire; the TypeScript `EventDTO` (`web/src/lib/observability-api.ts`) mirrors the field. The frontend `getLogs` / `getSpans` / `getOtelEvents` clients accept `activityKind` + `activityId` params. Locked in by `internal/api/otel_activity_filter_test.go` (5 cases: per-kind logs/spans/events filtering, half-set fallthrough, table-driven `parseActivityFilter` behavior).
- **SliderWithInput composite UI component for bounded numeric ratios/percents (slider + numeric input + optional reset).** New `web/src/components/ui/slider-with-input.tsx` pairs a Radix Slider with a numeric `<Input>` mirror that commits on blur / Enter (Escape reverts) — half-typed values like `"0."` no longer snap the slider back, out-of-range typed values are clamped on commit and rewritten in the visible text, and non-numeric input flips `aria-invalid="true"` without bubbling to the parent. Optional `onReset` renders a ghost "Reset" button after the input. The composite owns its `inputText` state mirror so a parent can keep using a `(value, onValueChange)` controlled-prop shape; `data-testid` lands on the wrapper and `inputTestId` is forwarded to the inner `<input>` so existing test selectors (e.g. `confidence-floor-input`) keep working unchanged. The `SettingField` `KindRatio` branch (`web/src/components/SettingField.tsx`) now delegates to this composite, replacing the previous bespoke slider+input pair. Locked in by `web/src/components/ui/__tests__/slider-with-input.test.tsx` (13 cases covering slider drag, blur commit, Enter commit, clamp-to-max, clamp-to-min, non-numeric rejection, Escape revert, half-typed-value isolation, Reset visibility, disabled cascade, and testid forwarding) and the updated `web/src/components/__tests__/SettingField.ratio.test.tsx` (clamp-on-commit semantics, slider keyboard parity, tab order, Modified+Reset flow).
- **`books.cover_generation` additive cache-bust counter.** Migration `internal/db/migrations/026_book_cover_generation.sql` adds an `INTEGER NOT NULL DEFAULT 0` column the enrichment apply path bumps on every invocation — including no-op merges where every field would be a wash. Surfaced as `Book.CoverGeneration` (`internal/models/book.go`), threaded through `bookListDTO` / `bookDetailDTO` (`internal/api/books.go`) on the wire as `coverGeneration`, and baked into the frontend cover URL helper `web/src/lib/cover-url.ts::coverBustValue` so the bust value is now `${updatedAt}.${coverGeneration}` instead of `${updatedAt}` alone. Backed by the new `BookRepository.BumpCoverGeneration(ctx, tx, bookID)` repo method (`internal/db/books.go`) and a `WithTxWriter` helper that lets the apply path commit the row update + bump in one transaction. The frontend `Book` TS type (`web/src/lib/types.ts`) learns an optional `coverGeneration?: number` (readers MUST treat `undefined` as `0` for backward compat). Locked in by `internal/services/enrichment_apply_test.go::TestApplyMergedToBook_NoOpStillBumpsCoverGen` (no-op merge still advances the counter), `TestApplyMergedToBook_ChangedAlsoBumpsCoverGen` (mutating apply also bumps), and `web/src/components/__tests__/BookCover.test.tsx` ("no-op apply still rotates URL via coverGeneration bump", "missing coverGeneration falls back to .0").
- **`/api/deps` host-bind-missing remediation hint.** `internal/api/deps.go::remediationForHealth` now recognises the docker daemon's `bind source path does not exist` phrase and returns a structured `Remediation{Kind: "host-bind-missing", Doc: "https://github.com/wallstop/lit-ledger/blob/main/docs/runbooks/supervisor-host-bind.md"}` (empty `Command` — the fix is operator-side compose config, not a shell one-liner). The Settings `DependencyStatusCard` (`web/src/components/DependencyStatusCard.tsx`) renders a yellow warning banner with an "Open runbook" link when this kind appears, mirroring the styling of the existing `dev-no-supervisor` banner. The frontend `DependencyRemediation.kind` discriminator (`web/src/lib/types.ts`) accepts the new kind. New runbook at [`docs/runbooks/supervisor-host-bind.md`](docs/runbooks/supervisor-host-bind.md) documents symptom, root cause, fix, and verification. Locked in by `internal/api/deps_internal_test.go::TestRemediationForHealth_HostBindMissingFires`+`TestRemediationForHealth_HostBindMissingNoFireWhenExternal`, `internal/api/deps_test.go::TestDepStatus_HostBindMissingIncludesRemediation`, and Vitest cases in `web/src/components/__tests__/DependencyStatusCard.test.tsx` (banner renders on host-bind-missing kind; absent on other kinds; doc anchor href equals the wire URL exactly).
- Deps lifecycle reconciler + observability drill-down + multi-severity logs + KindRatio slider. Bundled set of load-bearing fixes against the system-status / observability stack: (1) the auto-host dependency reconciler (`internal/deps/reconciler.go`) retries `EnsureRunning` with backoff on transient supervisor RPC failure; deps surface in the Activity page only while transitioning (`phase=pulling`/`starting`) so a healthy dep doesn't pollute the active-work table; new `POST /api/deps/:id/ensure` and `POST /api/deps/:id/restart` endpoints give operators an explicit recovery path. (2) The Latency dashboard panel (`web/src/components/observability/LatencyPanel.tsx`) supports drill-down by route / provider / span name, internal/external scope filtering, and a configurable percentile selector (`p50/p75/p90/p95/p99` plus a `Use custom` text input parsed by `parsePercentileSpec` so an operator can plot `p99.9`/`p99.99` ad hoc); the Y-axis uses the new `niceScale` helper for stable ticks so a single outlier bucket cannot dominate the range. (3) The Logs panel takes a multi-severity filter (`DEBUG/INFO/WARN/ERROR` set semantics) with `?level=` repeat-param wire format and a `before=<rfc3339>` cursor for `Load older` pagination; CSV/JSON/text export honors the same filter so the downloaded file equals the rendered table by construction. (4) Outbound HTTP clients in provider-facing packages (`internal/sources/`, `internal/recommendations/`, `internal/integrations/`, `internal/notifications/`, `internal/llm/`, `internal/metadata/`, `internal/api/`) flow through the new `observability.NewProviderClient(name)` / `NewProviderClientWithTimeout(name, base, timeout)` factory so OTel spans carry a `provider` attribute; the new CI guard `scripts/lint-provider-tagged-clients.sh` (wired into `make lint-backend`) locks the invariant with a `// observability-lint-allow: <reason>` escape hatch for genuine exceptions. (5) New `KindRatio` settings kind (stored as a string-formatted float in `[0.0, 1.0]`, canonical two-decimal form `'0.85'`) renders as a Slider+numeric-input pair in the Settings UI; the bulk-enrichment confidence floor (`enrichment.bulk.confidence_floor`) is migrated to `KindRatio`. (6) The Activity page (`web/src/pages/Activity.tsx`) is wrapped in `<ErrorBoundary>` with explicit loading / error / ready branches so a transient snapshot fetch failure no longer leaves the page blank on first load. Skill updates: `dependency-autohost.md` adds the lifecycle-reconciliation invariant; `supervisor-rpc-contract.md` documents `Status` vs `Ensure` distinction; `quick-launch-dev.md` adds deps-stack recovery; `dashboard-composition.md` mandates drill-down + `niceScale` for axis discipline; `otel-first-logging.md` adds operator-rules for multi-severity filters and provider-tagged clients; `ui-empty-error-states.md` adds the multi-source-pages sub-section; `metadata-enrichment-ux.md` adds settings rendering rules for bounded numerics; `settings-registry.md` documents `KindRatio`. CI guard `lint-ensure-running-callers.sh` proves the reconciler is wired; `lint-provider-tagged-clients.sh` proves every outbound client is tagged.
- Bulk enrichment per-process settings + per-job overrides. Two new app_config keys land in `internal/settings/enrichment.go` — `enrichment.bulk.confidence_floor` (default `0.85`, validated to `[0.0, 1.0]`) and `enrichment.bulk.merge_strategy` (KindEnum: `blank-wins` / `confident-overwrite`, default `blank-wins`). The bulk job worker (`internal/services/enrichment_job_service.go::processOne`) reads the resolved `services.BulkApplyPolicy` ONCE per job (cached, so an operator editing the setting mid-run cannot mid-job change the floor) and threads it through every per-book apply call. Below-floor results return the new `services.ErrBelowConfidenceFloor` sentinel; the audit row records `Skipped` with a reason starting with the constant `services.LowConfidenceSkipReasonPrefix` (`"low-confidence:"`) so operators can filter the per-book table by confidence skips. The `confident-overwrite` strategy consults the per-field provenance map produced by `mergeBestCandidate` so a high-confidence contributor can replace a curated value while a sub-floor sibling on the same merged result still falls back to blank-wins. New per-job override fields on `POST /api/enrichment/jobs` (`confidenceFloor` / `mergeStrategy`) land on the new `enrichment_jobs.confidence_floor` / `merge_strategy` columns added by migration `025_enrichment_jobs_policy_columns.sql`; the API echoes the resolved policy on the 202 response. Range and enum violations surface as `services.ValidationError` (literal Message, dynamic context in Detail) per CLAUDE.md rule 15. Frontend dialog (`web/src/components/EnrichmentFilterDialog.tsx`) gains a "Quality" section seeded from `/api/config` with a confidence-floor numeric stepper (0.50–1.00, step 0.05) and a merge-strategy radio; per-job overrides are POSTed only when the user changed the value from the resolved default. Locked in by `internal/services/enrichment_apply_test.go` (rejects below floor, confident-overwrite replaces curated, blank-wins regression sentinel, per-field floor respected), `internal/services/enrichment_job_service_test.go::TestEnrichmentJobService_LowConfidenceMarksSkipped`, `internal/api/enrichment_jobs_test.go` (accepts/echoes confidenceFloor, rejects out-of-range floor, rejects unknown strategy), and `web/src/components/__tests__/EnrichmentFilterDialog.test.tsx` (renders + seeds + submit-omits-defaults). Skill updates: `.llm/skills/enrichment-jobs.md` replaces "Auto-Apply" with the two-mode "Bulk Apply Policy" model; `.llm/skills/metadata-enrichment-ux.md` adds the "Bulk vs Per-Book Parity Invariant"; `.llm/context.md` adds rule 24 (mergeBestCandidate + dedup-key parity).
- Observability ring buffer exports as CSV, JSON, or pasteable text. Four new sibling endpoints (`GET /api/otel/{logs,events,spans,metrics}/export`) drain the entire matching ring window and serve it as `application/json` (bare array, no `ListResponse` envelope), `text/csv; charset=utf-8` (RFC4180 via `encoding/csv`, `Content-Disposition: attachment; filename="<kind>-YYYY-MM-DD.csv"`), or `text/plain; charset=utf-8` operator-pasteable lines (`Copy as text` flow). The CSV column order, the TXT line format, and the sorted-keys `attributes_json` cell are byte-stable contracts asserted by `internal/api/otel_export_test.go` (`*_CSVHeaderStable`, `*_TXTLineFormat`, `TestExportLogs_AttributesSerializedSortedJSON`); unknown `?format=` values surface as a structured `services.ValidationError` (`TestExport_RejectsUnknownFormat`); the `?limit=` query param is intentionally ignored on exports (`TestExport_IgnoresLimitParam`) so an operator never gets a truncated paste. New web client wrappers (`exportLogs`/`exportEvents`/`exportSpans`/`exportMetrics` in `web/src/lib/observability-api.ts`) plus a `triggerBlobDownload` helper drive the dashboard's new `Export ▾` dropdown (`web/src/components/observability/ExportMenu.tsx`), wired into `ErrorsPanel` and `EventTailPanel` with three actions: Download JSON, Download CSV, Copy as text. The `EventTailPanel` trigger carries a tooltip flagging that exports come from the ring buffer (snapshot) rather than the in-component live tail. Skill updates: `dashboard-composition.md` documents the Export Affordance Invariant; `otel-first-logging.md` documents the operator-pasted text format.
- In-process realtime invalidation spine + bundled OTEL pipeline + in-app observability dashboard (Phase 1 + 2 + 3 of [Plan: Supervisor Fix + OTEL Migration + In-App Observability + Universal Realtime UI](./PLAN.md)). Every state-changing service now publishes structured events to a single in-process `eventbus.Bus` (`internal/services/eventbus/bus.go`) with the canonical topic set `books, loans, contacts, jobs, deps, system, notifications, config, schedules, calibre_libraries, ebook_sync, otel`. Topic constants are mirrored to `web/src/lib/realtime.ts::KNOWN_TOPICS` and the order is pinned by `web/src/lib/__tests__/topics-parity.contract.test.ts`. New SSE endpoint `GET /api/events?topics=<csv>` (`internal/api/events.go`) emits `{v, topic, action, resource, invalidate, payload, ts}` envelopes; the singleton frontend manager `web/src/lib/realtime.ts` dedupes connections with exponential-backoff reconnect, and the new `useRealtimeInvalidate(topics)` hook (`web/src/hooks/useRealtimeInvalidate.ts`) iterates `invalidate[]` calling `queryClient.invalidateQueries`, replacing the previous `refetchInterval` polls on Library, Dashboard, Loans, Contacts, Settings, EnrichmentJobs, EbookSync, CalibreLibraries, Recommendations, BookDetail, and ImportExport. The legacy `NotificationCenter` 30 s fallback poll and a SHORT 2 s while-active-job poll on `Library.tsx` are the only documented allowlisted exceptions, asserted by `web/src/__tests__/no-refetch-interval.contract.test.ts`. New `RealtimeStatusBadge` (`web/src/components/RealtimeStatusBadge.tsx`) and `useRealtimeStatus` hook surface SSE connection health.
- OTEL-first logging, metrics, and traces. New `internal/observability` package initializes process-wide tracer/meter/logger providers (`otel.go`) with two parallel exporters: an OTLP-HTTP exporter to the bundled Grafana LGTM collector and an always-on in-memory `RingExporter` (`internal/observability/ringbuf/ring.go`) retaining the last 1000 spans / log records / metric points / events. The Echo `RequestLoggerWithConfig` block in `cmd/server/main.go` is replaced by `otelecho.Middleware("lit-ledger")` plus a thin meter middleware recording `http.server.requests` and `http.server.duration`. Loggers are created via `otelslog`-bridged constructors and injected; `slog.Default()` and `log.Printf`/`log.Println`/`log.Fatal*`/`log.Print` are now banned outside the OTEL init by AST contract test `internal/contracts/log_default_contract_test.go`. New env vars `OTEL_EXPORTER_OTLP_ENDPOINT` (default `http://lit-ledger-otel:4318` in compose) and `LIT_LEDGER_OTEL_BUNDLED` (default `true`) control export wiring; both documented in `docker/otel/README.md`. New endpoints `GET /api/otel/{spans,metrics,logs,events}` (`internal/api/otel.go`) expose the ring buffer to the in-app dashboard.
- Bundled `lit-ledger-otel` service in `docker/docker-compose.yml` running `grafana/otel-lgtm` (single-image OpenTelemetry Collector + Loki + Tempo + Pyroscope + Prometheus + Grafana) with anonymous Grafana access pinned to `Viewer` (`GF_AUTH_ANONYMOUS_ORG_ROLE=Viewer`, never the upstream Admin default). Provisioned dashboards under `docker/otel/dashboards/` cover HTTP request rate + latency, error logs, and queue depth; `docker/otel/grafana-provisioning/` registers the dashboards directory non-recursively against the upstream-shipped Prometheus/Loki/Tempo/Pyroscope datasources. README documents auth posture, recommended `127.0.0.1` port binding, and the env vars.
- `/admin/observability` SPA route (`web/src/pages/Observability.tsx`, admin-gated by the existing route guard) with six panels: request rate by route, latency p50/p95/p99 (Recharts line chart over the `http.server.duration` histogram), errors over time + last 50 ERROR records, queue depth + active jobs, dependency health (driven by `/api/system/status`), and a live event tail. The dashboard subscribes to `system,otel,jobs,deps` so panels refresh reactively. New top-level `/activity` route (`web/src/pages/Activity.tsx`, signed-in users see their own jobs) renders the reusable `<JobsPanel>` (`web/src/components/JobsPanel.tsx`, extracted from `EnrichmentJobs.tsx`) listing every in-flight enrichment job, calibre sync, mega backup, and dependency `EnsureRunning` call. `<JobsPanel>` is also embedded in the observability dashboard. New `internal/services/activity_service.go` aggregates active work and subscribes to `bus` topic `jobs` plus the supervisor for live state. Recharts (`recharts@^3`) added as the only new chart dependency.
- Supervisor recovery commands: `make supervisor-doctor` (always safe; `scripts/supervisor-doctor.sh` reports `getent group $(RUNTIME_GID)`, named-volume inode, `docker exec stat /run/lit-ledger/supervisor.sock` from both containers, and a parsed diagnosis of `volume gid mismatch | socket missing | supervisor process not running | ok`) and `make supervisor-reset` (destructive; `scripts/supervisor-reset.sh` requires `CONFIRM=1` to run — without it prints the doctor output plus the exact command it would run and exits 0 with a `REFUSAL:` banner). Both backed by `docker_integration`-tagged `internal/supervisor/compose_socket_integration_test.go` which spins up compose, exec-stats the socket from the main container, sends a `Ping` RPC, and tears down. New CI job `supervisor-integration` (`.github/workflows/ci.yml`) gates merges on the integration test passing under `RUN_DOCKER_INTEGRATION=1`. Fast YAML contract `docker/supervisor_compose_contract_test.go` (runs every CI job) asserts the `supervisor-socket` volume, matching `RUNTIME_GID` build args across services, and `SUPERVISOR_SOCKET_PATH` parity with the volume mount.
- Seven new contract tests lock the new conventions in: (1) `cmd/server/otel_init_contract_test.go` AST-asserts `observability.Init` is called before `api.RegisterRoutes` and that `middleware.RequestLoggerWithConfig` is absent; (2) `internal/contracts/log_default_contract_test.go` bans `slog.Default(`, `log.Printf`, `log.Println`, `log.Fatal*`, `log.Print` across `cmd/`+`internal/`; (3) `internal/contracts/eventbus_emission_contract_test.go` AST-walks every `*_service.go` and requires `Create`/`Update`/`Delete`/`Save`/`Apply`/`Mark*`/etc. methods to call a `Bus.Publish` symbol (or a transitively-publishing `publish*` helper) with a documented allowlist for read-only / topic-rider services; (4) `web/src/__tests__/no-refetch-interval.contract.test.ts` bans the literal token in `pages/`+`components/`; (5) `internal/contracts/events_envelope_contract_test.go` runtime-creates a book and asserts the SSE envelope shape on `/api/events`; (6) `docker/supervisor_compose_contract_test.go` (above); (7) `internal/supervisor/compose_socket_integration_test.go` (above). Plus `internal/services/eventbus/topic_publisher_contract_test.go` requires every `KnownTopics` member to have at least one production publisher, and `web/src/lib/__tests__/topics-parity.contract.test.ts` asserts the Go and TypeScript topic lists match exactly in order.
- Four new `.llm/skills/` files (each ≤ 280 lines, registered in `.llm/skills-index.md`): `realtime-by-default.md` (every list/detail query uses `useRealtimeInvalidate`; `refetchInterval` is forbidden; service mutations must publish to the bus; event-envelope reference), `otel-first-logging.md` (no `slog.Default()` / `log.*`; loggers come from constructors; how to add a metric/span; ring-buffer guarantees), `dashboard-composition.md` (how to add a panel; design constraints; charting library boundaries), `supervisor-volume-hygiene.md` (when to run `supervisor-reset`; what the integration-test failure means; symptoms vs. root cause).
- LLM skill deltas + CLAUDE.md rules 25-27 capturing supervisor host-path, bulk-enrich invalidate, and activity-correlation invariants for systematic regression prevention. Adds an invariant 12 ("Host-path bind contract") + Common-Mistakes row to `.llm/skills/dependency-autohost.md`; adds "Bundled collector startup must fail loud" + "Activity correlation" sections to `.llm/skills/otel-first-logging.md`; extends the cover-cache-bust + Settings Rendering Rules sections and adds a new "Auto-refresh invariant" section to `.llm/skills/metadata-enrichment-ux.md`; adds an "Activity drill-down" section to `.llm/skills/dashboard-composition.md`; adds a "Bundled OTel collector" pointer to `.llm/skills/quick-launch-dev.md`. Three new numbered Go contract rules (25, 26, 27) appended to `.llm/context.md` lock the same invariants at the top-level rule set.

### Changed

- **Three at-cap skills split into focused parent + sibling pairs.** PR-D4 brings `.llm/skills/otel-first-logging.md` (278→239), `.llm/skills/quick-launch-dev.md` (295→235), and `.llm/skills/validate-before-commit.md` (288→246) back to safe headroom under the 250-line target by extracting cohesive subsections into siblings: `.llm/skills/otel-export-formats.md` (operator-pasted text format for `/api/otel/{kind}/export?format=txt`, the multi-severity filter contract, and PII/secret risk disclosure for ring exports), `.llm/skills/quick-launch-dev-troubleshooting.md` (FD/inotify preflight, EMFILE/ENOSPC fallbacks, deps-stack `/api/deps` recovery, Vite watcher guidance, process cleanup pattern, and the dev script test surface), and `.llm/skills/static-analysis-gates.md` (errcheck / govulncheck / gosec / nilaway policy plus the ESLint security plugin scope and type-aware rule set). Each parent gains a pointer paragraph at the section's prior location and a `## Related Skills` entry; each sibling carries the mirror cross-link. `.llm/skills-index.md` regenerated via `make generate-skills-index` (61 total skills now). `make lint-skill-sizes` reports zero CRITICAL warnings; `make lint-llm-instructions` passes; no broken cross-references.
- **Frontend ESLint gains `eslint-plugin-security` (recommended set) plus the type-aware `@typescript-eslint/no-floating-promises` and `await-thenable` rules.** `web/eslint.config.js` adds a security-plugin block scoped to `src/**/*.{ts,tsx}` (config files, `eslint-rules/`, and `scripts/` legitimately use `child_process`/dynamic require/`fs` and are out of scope) with the noisy `security/detect-object-injection` disabled (high false-positive rate against typed `Record<string, T>` lookups; TypeScript's own type narrowing covers the prototype-pollution class this rule targets); test files additionally suppress `security/detect-non-literal-fs-filename` and `security/detect-non-literal-regexp` since fixtures are project-controlled. Type-aware rules required wiring `parserOptions.project` to the four real tsconfigs (`tsconfig.app.json`, `tsconfig.test.json`, `tsconfig.node.json`, `e2e/tsconfig.json`); the security plugin runs in the same parser pass so total `npm run lint` wall-time only rose from ~10.5s to ~14.5s (~1.4x). Findings fixed in this PR: 97 `no-floating-promises` errors across 27 files (overwhelmingly `void queryClient.invalidateQueries(...)` / `void navigate(...)` patterns from React Query mutations and react-router v7 navigation), and 60 `?.`->`.` mechanical removals from a trial of `no-unnecessary-condition`. The latter rule was ultimately dropped from this PR (~40 residual semantic warnings in production code remain — defensive narrowing on API responses + `??` fallbacks the rule deems unreachable; `--max-warnings=0` makes incremental enablement impractical, so re-enablement is queued for a follow-up audit). `validate-before-commit.md` documents the new rules and the lint timing budget.
- **`errcheck` is now enforced in `golangci-lint`** with a documented exclusion policy. `.golangci.yml` adds `errcheck` to the linter set with an `exclude-functions` list covering canonical idiomatic discards (deferred `Close` on `io.Closer` / `*os.File` / `*sql.Rows` / `*sql.Stmt` / `*sql.DB`, deferred `Tx.Rollback` after Commit-or-fail, idempotent `os.Remove` / `os.RemoveAll`, archive/gzip/multipart writer Close on the test-fixture path, plus the `*db.DB`, `*calibre.Reader`/`Writer`, `services.calibreReader`, and `services.SourceSchedulerService.Stop` project wrappers). Each logical group of exclusions carries a WHY comment so the policy is self-documenting, and `.errcheck-excludes` is checked in so a standalone `errcheck -exclude .errcheck-excludes ./...` produces the same 0 findings as `golangci-lint`. Three real swallowed errors uncovered while wiring the linter are now logged: `internal/services/mega_backup_service.go::runBackupAsync` previously discarded `repo.UpdateHistory` (panic-recover, failure, completion paths), `repo.CreateManifestEntries`, and `applyRetention` errors; each now logs at Error/Warn with the backup ID so retention drift and history-write failures are visible in operator logs. `internal/deps/reconciler.go` makes the fire-and-forget `runEnsure` call site explicit (`_, _ =`) with a comment noting `runEnsure` already publishes Failed + records backoff on its own error path. The `validate-before-commit` skill notes that `golangci-lint run ./...` now blocks on `errcheck`.
- **Bundled OTEL collector is a hard prereq when `LIT_LEDGER_OTEL_BUNDLED` is unset/true.** `scripts/dev.sh::ensure_bundled_otel` and `scripts/dev-deps-up.sh` now exit non-zero with a remediation hint (compose file path, `lit-ledger-otel` exit code, last 50 log lines, `LIT_LEDGER_OTEL_BUNDLED=false` / `--no-otel` opt-out instructions) when `docker compose up lit-ledger-otel` fails, instead of warning and continuing — silently disabling exporters at backend startup produced a single warn line and then weeks of missing telemetry. Operators who explicitly opt out (`LIT_LEDGER_OTEL_BUNDLED=false` or `--no-otel`) skip the collector entirely with no WARN. Complementarily, `internal/observability.Init` now demotes the runtime "OTLP endpoint unreachable" log to INFO when the operator did NOT explicitly set `OTEL_EXPORTER_OTLP_ENDPOINT` AND the resolved endpoint matches one of the synthesised defaults (`http://lit-ledger-otel:4318` / `http://127.0.0.1:4318`); the WARN severity is preserved when the operator set the env explicitly (their collector failed; they need to know). Locked in by `internal/observability/otlp_warn_severity_contract_test.go` (helper + handler-record matrix), `scripts/dev-deps-otel-required.test.sh` (success / failure / opt-out cases), and the renamed `scripts/dev-deps.test.sh::test_dev_deps_up_otel_failure_is_fatal`.
- **Confidence floor in "Enrich Library" dialog uses SliderWithInput instead of bare number input.** `web/src/components/EnrichmentFilterDialog.tsx` swaps the previous `<Input type="number" min={0.0} max={1.0} step={0.05}>` for `<SliderWithInput min={0} max={1} step={0.01} decimals={2} onReset={() => setFloor(null)}>` so the operator can drag the slider for quick adjustments OR type a precise value into the paired input (commit on blur / Enter, Escape reverts) without losing the existing `null = use server default` sentinel — the new "Reset to default" ghost button restores `null` so the per-job override is omitted from the POST body. The `confidence-floor-input` testid is forwarded onto the composite's inner `<input>` so existing `EnrichmentFilterDialog.test.tsx` selectors keep working; the previously hard-coded `input.type === "number"` assertion is updated to `inputmode === "decimal"` (the composite uses `type="text"` + `inputMode="decimal"` so half-typed values like `"0."` aren't sanitized away by the browser before our commit handler can see them).
- **Terminal enrichment-job event invalidates `["books"]`.** `EnrichmentJobService.publishStatus` (`internal/services/enrichment_job_service.go`) now appends `[]string{"books"}` and `[]string{"enrichment-jobs", "active"}` to the `WithInvalidate` arg list whenever the published status is terminal (`completed` / `failed` / `cancelled`), via the new helper `enrichmentTerminalInvalidate(jobID)`. Non-terminal frames (queued / running) are unchanged so a job in flight does not trigger a global library refetch on every per-book progress tick. The terminal frame is the safety net that catches stale grids when bulk-apply backpressure sheds the per-row TopicBooks frames the enrichment service emits during the run. Locked in by `internal/services/enrichment_job_eventbus_test.go::TestPublishStatus_TerminalIncludesBooksKey` (table-driven over completed/failed/cancelled) and `TestPublishStatus_NonTerminalDoesNotIncludeBooksKey`. CLAUDE.md rule 26 makes the invariant a permanent contract; enforced source-side by `internal/services/enrichment_job_terminal_invalidate_contract_test.go` (AST scan that asserts every `eventbus.MustNewEvent(eventbus.TopicJobs, eventbus.ActionStatus, …)` whose surrounding context references a terminal status carries `[]string{"books"}` either inline OR via the `enrichmentTerminalInvalidate` helper). The frontend `Library.tsx` page also gains a belt-and-suspenders `useEffect` that fires `queryClient.invalidateQueries({ queryKey: ["books"] })` on the running → terminal/null transition of `activeEnrichJob.status`, catching SSE drops; covered by `web/src/pages/__tests__/Library.bulk-refresh.test.tsx` and `web/src/hooks/__tests__/useRealtimeInvalidate.test.tsx` (terminal frame's invalidate payload still drives the books refetch even when per-book frames are dropped).
- **Supervisor bind-source env contract: hard cutover from `SUPERVISOR_*_PATH` to `SUPERVISOR_*_HOST_PATH`.** The previous `SUPERVISOR_CALIBRE_LIBRARY_PATH` and `SUPERVISOR_OLLAMA_DATA_PATH` env vars defaulted to the supervisor's own in-container view (`/var/lib/lit-ledger/...`) and were forwarded as bind sources to the host docker daemon — which had no such paths and surfaced `bind source path does not exist` on every dep `EnsureRunning` call. The supervisor now reads `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH` and `SUPERVISOR_OLLAMA_DATA_HOST_PATH` (REQUIRED, no defaults), and `internal/supervisor/dockerspecs.go::validateHostBindPath` refuses any value under `/var/lib/lit-ledger/` with a remediation pointing at the host filesystem path the dep should bind-mount. `cmd/supervisor/main.go` now logs every honoured `SUPERVISOR_*` env at startup so misconfigs are visible in container logs. `docker/docker-compose.yml`, `docker/docker-compose.dev-deps.yml`, and `scripts/dev.sh` are updated in lockstep; `scripts/dev.sh::start_deps_stack` exports the host paths and runs a post-`docker compose config` drift check that aborts startup with a remediation banner if the resolved values disagree with what dev.sh just `mkdir -p`'d (the check uses exact-match comparison on the extracted value so an empty `LIT_LEDGER_REPO_ROOT` interpolation cannot bypass it via substring containment). **Operator action when upgrading**: any external compose / systemd / k8s file that set `SUPERVISOR_CALIBRE_LIBRARY_PATH` / `SUPERVISOR_OLLAMA_DATA_PATH` MUST be edited to use the `_HOST_PATH` suffix and point at a real host filesystem path; the supervisor will fail at startup with a remediation hint otherwise. Locked in by `internal/supervisor/dockerspecs_test.go::TestValidateHostBindPath`+`TestDefaultServiceSpecs_RequiresHostPathEnvs`, `internal/supervisor/host_bind_source_contract_test.go` (AST scan: no mount.Mount Source string-literal under `/var/lib/lit-ledger/`; defaultServiceSpecs only reads keys ending in `_HOST_PATH`; every mount.Mount Source has a permitted shape — function param, `*_HOST_PATH` os.Getenv, or a non-`/var/lib/lit-ledger/` literal), `cmd/supervisor/main_test.go::TestLogSupervisorEnv_LogsAllKeys`+`TestSupervisorEnvKeys_IncludesHostPathEnvs`, `docker/dev_deps_compose_contract_test.go::TestDevDepsComposeHostPathEnvs`, `docker/supervisor_compose_contract_test.go::TestProductionComposeHostPathEnvs`, and `scripts/dev.test.sh::test_start_deps_stack_exports_host_path_envs`+`test_start_deps_stack_fails_on_compose_env_drift` (the latter also asserts the drift check halts BEFORE `docker compose up` is invoked).
- **`scripts/dev.sh` bundled OTEL collector is fail-loud.** `ensure_bundled_otel` previously warned on `docker compose up` failure and continued, so a broken bundled-LGTM stack produced a single `OTLP endpoint unreachable at startup; disabling OTLP exporters for this process` warn line and then silently dropped weeks of telemetry. The function now prints a multi-line remediation banner (compose file path, exit code, last 50 log lines, `--no-otel` instruction) and returns non-zero, propagated through `main()` to abort backend startup. Operators who legitimately want to skip the bundled collector pass the new `--no-otel` CLI flag (sets `OTEL_OPT_OUT=1`), which short-circuits `ensure_bundled_otel` to a silent no-op. The "no Docker on host" branch keeps a one-line WARN because dev.sh on a laptop without Docker is a normal workflow with no compose stack to fail. Locked in by `scripts/dev.test.sh::test_ensure_bundled_otel_failloud_when_compose_fails` (asserts non-zero return + multi-line banner) and `test_no_otel_flag_skips_ensure_bundled_otel` (asserts no docker calls when `OTEL_OPT_OUT=1`).
- Bulk metadata enrichment now selects candidates by cross-provider confidence rather than provider-registration order. The new `internal/metadata/merge_best.go::mergeBestCandidate` flattens every provider's `SourceResult.Candidates`, dedupes by ISBN-13 → ISBN-10 → normalized title|author key (mirroring the frontend `web/src/lib/candidates.ts::dedupKeyForCandidate`), keeps the highest-confidence representative per dedup group (lexicographic source name tie-break for determinism), and uses the top winner as the merge skeleton with lower-confidence winners filling blank fields. `metadata.EnrichmentResult` grows three new fields — `TopConfidence`, `ContributingSources`, `ContributingByField` — that surface per-field provenance to downstream callers. The legacy provider-priority `merge` shim is preserved (marked deprecated) and now delegates to `mergeBestCandidate` so any orphan caller still works. Locked in by `internal/metadata/merge_best_test.go` (cross-provider winner, secondary fills blank, dedup, tie-break, contributing-sources order, frontend parity) and a Vitest mirror at `web/src/lib/__tests__/candidates.test.ts`. Operator impact: a bulk enrichment that previously took an OpenLibrary 0.70 over a Google Books 0.95 now picks the higher-confidence record; per-book results may shift on a re-run.

### Fixed

- Book search now normalizes repository-level pagination before SQL execution,
  matching list behavior and avoiding SQLite/Postgres drift for negative
  limits, oversized limits, and negative offsets.
- Book search ordering now uses the book ID as a deterministic tie-breaker
  after equal full-text rank scores, keeping paged search results stable.
- Main-push CI now handles the previously failing gate set: the frontend ESLint
  declarations and lockfile are back on the enforced ESLint 9 stack, mobile
  TypeScript resolves hoisted React types, Unix-socket API tests use the short
  socket-path helper with Windows diagnostics, Calibre writer tests use a
  cross-platform helper process instead of `/usr/bin/true`, and the supervisor
  image build tolerates an existing numeric `DOCKER_GID` group in Alpine.
  `scripts/eslint-major-guard.test.sh` adds data-driven coverage for the guard
  and checks the live `web/package.json` so major drift fails before CI's
  frontend lint prerequisite blocks the test matrix.
- Realigned the Compose-pinned Calibre and Ollama dependency images with the
  supervisor's canonical defaults (`linuxserver/calibre:9.7.0` and
  `ollama/ollama:0.22.1`) so the image-tag consistency contract and
  `make agent-workflow-checks` no longer fail on drifted dep image entries.
- Database `Close()` no longer emits a spurious `PRAGMA optimize` warning when running against Postgres; the shutdown pragma is now gated on the SQLite dialect.
- Docker release builds now copy `apps/mobile/package.json` before `npm ci`, and a workspace-manifest contract checks every root npm workspace manifest is present before the install layer so future workspace additions cannot silently drift out of the image build context.
- Auto-hosted dependency startup now exposes actionable diagnostics instead of silent/stale Activity rows. Reconciler dep events invalidate `["activity"]`, carry `status`/`phase`/`diagnostic` plus attempt/deadline metadata, and `/api/deps` overlays reconciler phase onto `deps.Health` so Settings cards show the real lifecycle. Activity rows hide stale `starting`/`pulling` once a dep is actually healthy, render diagnostic text, and refresh while dep progress is time-derived. Supervisor image pulls now parse Docker's JSON progress stream and surface stream errors; `Status` respects context cancellation while another Docker operation holds the per-dep lock and treats Docker `unhealthy` healthchecks as unhealthy with the latest probe output. The lit-ledger supervisor RPC client now uses the reconciler's 5-minute cold-pull budget instead of a 30-second cap. OTLP HTTP exporters now send to `/v1/{logs,traces,metrics}` under the configured collector base URL, fixing root-path `404 Not Found` exporter errors against `:4318`. Locked in by new coverage across `internal/deps`, `internal/services`, `internal/api`, `internal/supervisor`, `internal/observability`, and `web/src/components/__tests__/JobsPanel.test.tsx`.
- Native and containerized auto-hosted dependency startup now self-heals Docker topology drift and returns runtime-appropriate endpoints. The supervisor recreates managed Calibre/Ollama containers when Docker reports a stale network, when a running container is attached to the wrong network, or when immutable host port bindings drift. Host-native `scripts/dev.sh` and `scripts/dev-deps-up.sh` publish managed deps on localhost, containerized dev binds to the detected host-gateway IP and refuses DNS-only bind inference without an explicit `SUPERVISOR_HOST_BIND_IP`, `LIT_LEDGER_DEPS_DEV_FALLBACK=1` now also steers Ollama LLM requests to external mode, and production compose keeps the standalone `llm` profile on `http://ollama:11434` without claiming the supervisor-managed `lit-ledger-ollama` DNS name.
- **Bumped pinned dep images** to `linuxserver/calibre:9.7.0` and `ollama/ollama:0.22.1`; previous pins were no longer published on Docker Hub. Added a supervisor `prePullImage` preflight that surfaces unpullable images at first `EnsureRunning`, an `image_tag_consistency_contract_test.go` invariant, a `make check-dep-images` Docker Hub probe (also wired into a new nightly + per-PR workflow), a Dependabot watcher for `/docker` (deps file renamed to `docker/docker-compose.dependencies.yml` so the watcher actually scans it), and CLAUDE.md Rule 28 (also bumps the supervisor Dockerfile baked ENV defaults).
- **Stale covers after a no-op enrichment apply.** `EnrichmentService.ApplyMergedToBook` (`internal/services/enrichment_apply.go`) previously returned without touching the row when every merged field was a wash, so `book.updated_at` did not advance and the frontend cover URL — which busted only on `updatedAt` — kept the browser serving the previous cover image for up to an hour (the cover endpoint sets `Cache-Control: private, max-age=3600`). The apply path now ALWAYS bumps the new `cover_generation` counter via `BookRepository.BumpCoverGeneration` regardless of whether any other column changed; when the merged result also mutates fields, the bump shares a transaction with the row update via the new `BookRepository.WithTxWriter` helper so a tx rollback rolls both back. The frontend cover URL helper composes `${updatedAt}.${coverGeneration}` so the bust value advances on either signal. Covered by `internal/services/enrichment_apply_test.go::TestApplyMergedToBook_NoOpStillBumpsCoverGen`. Combined with the terminal-job `["books"]` invalidate (above) and the Library belt-and-suspenders client-side invalidate, the "Enrich Library bulk run finished but my grid + covers stayed stale" failure mode is eliminated end-to-end.
- OTEL startup and host-native dev behavior are now reliability-safe by default. `internal/observability.NewConfigFromEnv` now uses a runtime-aware implicit OTLP endpoint (`http://lit-ledger-otel:4318` in containers, `http://127.0.0.1:4318` on host-native launches) without rewriting explicit operator-provided endpoints. `internal/observability.Init` now validates malformed OTLP endpoint strings as startup errors but treats startup reachability failures as degradable: it logs a startup warning, disables OTLP exporters for that process, and keeps in-process ring-buffer observability online. `scripts/dev.sh` and `scripts/dev-deps-up.sh` now best-effort ensure the bundled `lit-ledger-otel` service when Docker is reachable, with warn-and-continue semantics (including real docker compose exit codes) when OTEL bootstrap fails. OTEL SDK async error logs are now bounded by a normalized-key cooldown limiter with bounded key-cardinality state so repeated exporter failures do not flood logs. Locked in by `internal/observability/otel_test.go`, `scripts/dev.test.sh`, and `scripts/dev-deps.test.sh`.
- Dev-deps supervisor startup no longer crashes when the bind-mounted `${LIT_LEDGER_REPO_ROOT}/.dev/run` parent directory cannot be chmod'd due to host ownership mismatch. `internal/supervisor` now keeps strict behavior by default, adds a relaxed parent-dir-only chmod policy for permission errors, and still treats socket-file chmod failures as fatal. `cmd/supervisor` parses `SUPERVISOR_SOCKET_DIR_CHMOD_POLICY` (`strict|relaxed`, default strict) with clear startup validation errors. Dev sidecar wiring now passes host `RUNTIME_UID`/`RUNTIME_GID` build args, sets `SUPERVISOR_SOCKET_DIR_CHMOD_POLICY=relaxed` in `docker/docker-compose.dev-deps.yml`, and has `scripts/dev.sh` emit non-fatal socket-dir ownership diagnostics while both `scripts/dev.sh` and `scripts/dev-deps-up.sh` export uid/gid.
- Realtime invalidation pipeline now covers every state-mutation path, closing seven HIGH and four MEDIUM gaps from the Phase-2 review where services mutated repos without emitting on the eventbus. `EnrichmentService.ApplyMergedToBook` (the bulk worker's per-book apply), `IngestService.ingestBook` (webhook + folder-watch), `SyncService` config/event CRUD, `CalibreSyncService.AddLibrary`/`UpdateLibrary`/`DeleteLibrary`, `NotificationService.MarkAsRead`/`MarkAllAsRead`/`Delete`/`DeleteOlderThan`, `ImportService` CSV / JSON / LibraryThing TSV+RSS imports, and `MegaBackupService.SaveConfig`/`DeleteHistory`/`Verify` all now publish on their canonical topics with TanStack Query invalidation keys after the repo write returns nil. The Observability dashboard subscribes to `deps` in addition to `system,otel,jobs` so Health Panel transitions actually drive a refetch. `BookService.publishBookEvent` adds `["readingStatus"]` to its invalidate list so the Dashboard's reading-status counts card refreshes on every book mutation. `cmd/server/main.go` now publishes `TopicSystem` and `TopicOTEL` lifecycle frames at startup / shutdown so those topics are no longer silent. A new go/parser AST contract test (`internal/services/eventbus/topic_publisher_contract_test.go`) walks `internal/` + `cmd/` and asserts every member of `KnownTopics` has at least one production publisher, so a future regression that adds a topic without a producer fails CI. New page-level realtime topic test (`web/src/pages/__tests__/realtime-topics.contract.test.tsx`) mounts Dashboard, Loans, Contacts, Settings, EbookSync, CalibreLibraries, Recommendations, BookDetail, and ImportExport and asserts the SSE `?topics=...` query string matches the page's expected topic set.
- `scripts/dev.sh` now starts the supervisor sidecar so the auto-host Calibre/Ollama paths actually work in dev. Previously the script only ran the Go backend; the supervisor binary was never started, so the first `/api/deps/calibre` poll surfaced `supervisor Status failed: … dial unix /run/lit-ledger/supervisor.sock: connect: no such file or directory` (production was unaffected because `docker/docker-compose.yml` brings up both services). The fix is hybrid: when Docker is reachable (auto-detected, or forced via `--with-deps` / `LIT_LEDGER_DEV_WITH_DEPS=1`) the new `docker/docker-compose.dev-deps.yml` brings up the `lit-ledger-supervisor-dev` sidecar (the supervisor itself manages the `lit-ledger-calibre` / `lit-ledger-ollama` containers on first auto-mode access — they are NOT pre-launched by compose, which would conflict with the supervisor's own `dockerspecs.go` lifecycle) with a host-bind socket at `${LIT_LEDGER_REPO_ROOT}/.dev/run/supervisor.sock` (matched `RUNTIME_GID=$(id -g)` / `DOCKER_GID` build args so the in-container supervisor user can write the socket and the natively-running Go server can read it) that the Go server dials via `SUPERVISOR_SOCKET_PATH`; when Docker is unavailable (auto-detected, or forced via `--no-deps`) the script exports `LIT_LEDGER_DEPS_DEV_FALLBACK=1`, which makes `internal/api/deps_wiring.go` synthesise `dep.<id>.mode=external` for the running process only (no settings-row write). The new operator-facing wrapper `scripts/dev-deps-up.sh` lets developers stand up the dev deps stack independently. The `/api/deps` payload now carries an optional `remediation` field (`Kind: "dev-no-supervisor"`, `Command: "scripts/dev.sh --with-deps"`) when an auto-mode dep's reason still mentions `dial unix`, and the Settings UI's `DependencyStatusCard` renders a yellow Copy-able banner below the existing red error so developers immediately see the one-line fix instead of the opaque transport error. Both `internal/deps/calibre/manager.go` and `internal/deps/ollama/manager.go` now wrap `dial unix` reasons with `auto-host enabled but supervisor RPC unreachable: …` so the operator-facing string names the failure mode without losing the inner detail. Locked in by extended `scripts/dev.test.sh` coverage (CLI flag propagation, env-fallback resolution, auto-detect when docker is unavailable), the new Docker-gated `scripts/dev-deps.test.sh`, `internal/api/deps_test.go` (`TestDepStatus_DialUnixIncludesRemediation`, `TestDepStatus_NoRemediationWhenHealthy`, `TestDepStatus_NoRemediationWhenExternalMode`), `internal/api/deps_wiring_test.go` (`TestDepsWiring_DevFallbackOverridesAuto`, `TestDepsWiring_DevFallbackIgnoredWhenNotSet`), and `web/src/components/__tests__/DependencyStatusCard.test.tsx` (renders banner on remediation; clipboard copy; banner absent when remediation missing). `.dev/run/` is gitignored so the dev socket directory never leaks into the repo.
- "Reset to defaults" no longer wipes API keys (e.g. Google Books, TasteDive) on a routine reset. Previously the dialog claimed credentials would be preserved while the backend silently reset every `SensRedactInList`-tagged key — the visible "Also wipe API keys and secrets" checkbox only gated `SensSecret` values, not the (more common) `SensRedactInList` API-key class. Both the backend gate (`internal/settings/registry.go` `Defaults(includeSecrets)` and `internal/api/config_reset.go` `ResetAll`/`ResetKey`) and the Settings dialog (`web/src/components/ResetConfirmDialog.tsx`, `web/src/pages/Settings.tsx`) now treat any `Sensitivity >= SensRedactInList` setting as a credential that requires the explicit `includeSecrets=true` opt-in. The dialog's checkbox is relabelled "Also wipe credentials (API keys, tokens, secrets)" and its row list / confirm-button count reflow live as the user toggles it. The two `<ResetConfirmDialog>` instances rendered side-by-side in `Settings.tsx` (multi-key bulk + single-key per-field) now use distinct DOM ids on the credential-opt-in checkbox (`reset-confirm-include-secrets-bulk` / `reset-confirm-include-secrets-single`) so a label click can never activate the wrong dialog's control. Operators who relied on "reset wipes everything" must now check the credentials box explicitly. Locked in by `TestConfigResetAll_NoKeysResetsEveryResetable`, `TestConfigResetAll_IncludeSecretsTrueResetsCredentialKey`, `TestConfigResetKey_CredentialWithoutOptInReturns400`, `TestConfigResetKey_CredentialWithIncludeSecretsTrueResets`, `TestConfigResetAll_ExplicitCredentialWithoutOptInReturns400`, and `TestConfigResetKey_WireFormatIsQueryParamOnly` (per-key wire-format fence: the gate is `?includeSecrets=true` ONLY — a JSON body flag must not be honored, closing the dual-shape bypass) in `internal/api/config_reset_test.go`, plus Vitest coverage in `web/src/components/__tests__/ResetConfirmDialog.test.tsx` and `web/src/pages/__tests__/Settings.reset-dialog.test.tsx`.
- Library list-view multi-select parity. The grid view exposed per-row checkboxes that drove the contextual bulk-action bar; the list view rendered no such control, so a user in list view had no way to select books for bulk enrichment. The list view now renders the same checkbox affordance with the same `data-testid` shape, and the action bar appears at ≥1 selection regardless of view mode. The `ListSkeleton` adds a placeholder column so the layout doesn't shift when data resolves. Locked in by the new `Library bulk enrichment affordances > renders a checkbox in list view that triggers the action bar` Vitest case.
- `escapeLike` (`internal/db/books_enrichment_filter.go`) doc/code mismatch corrected: the comment described stripping `%` / `_` while the implementation substitutes them with a single space. The function's behaviour is intentional (avoids smuggling LIKE pattern semantics through a substring filter without an ESCAPE clause) and unchanged; only the doc comment is rewritten so the next reader does not chase a phantom bug.
- Bulk metadata enrichment now actually mutates the books rows. Previously `EnrichmentService.EnrichBook` (called per book by the bulk job) only persisted per-source `metadata_sources` rows; nothing wrote the merged result onto the `books` table. A "successful" bulk run left every book visually unchanged in the Library — users still had to open each book and click Apply on the EnrichmentPanel for hundreds of books in turn. The job worker now calls `EnrichmentService.EnrichBookAndApply`, which runs the fetch AND the apply atomically per book; merge rules mirror the EnrichmentPanel's per-field defaults ("blank wins" — curated values are preserved), and cover routing flows through the package-shared `services.RouteCoverFields` (extracted from `internal/api/books.go` so the same URL/path split semantics drive both the per-book PUT and the bulk apply). The Library page also grows a 5 s books-list refetch poll that activates only while a bulk job is running, so the merged metadata appears in the grid/list without forcing the user to navigate away. Locked in by `internal/services/enrichment_apply_test.go` (per-field merge, cover routing, blank-wins, no-op detection, nil-result guard), `TestEnrichmentJobService_BulkAutoApply` (real EnrichmentService + stub provider drives the worker; book row reflects merged metadata after job completes), and the new `Library bulk enrichment affordances > polls /api/books while a bulk job is running` Vitest case.
- Library list and book covers stayed stale after a metadata-enrichment apply. The `EnrichmentPanel.applyMutation.onSuccess` only invalidated the single-book React Query key (`["books", bookId]`), so the Library page list (`["books"]`) and the metadata-sources side panel (`["books", bookId, "metadata-sources"]`) kept their pre-apply data; the latter meant a re-enrich after apply rendered the wrong base state. Worse, the cover endpoint at `/api/books/:id/cover` sets `Cache-Control: private, max-age=3600`, so even after the React Query cache refreshed, the browser served the previous cover bytes for up to an hour — the user-visible "I picked a new cover and nothing happened" symptom on every metadata-apply that changed the cover. The apply path now invalidates all three keys (`["books"]`, `["books", bookId]`, `["books", bookId, "metadata-sources"]`); the new shared `coverUrlFor` helper (`web/src/lib/cover-url.ts`) appends `?v={book.updatedAt}` to every cover URL so a successful apply (which advances `updatedAt` via `BookRepository.Update` calling `models.Now()`) produces a new src URL the browser treats as a distinct resource. The cover endpoint's `Cache-Control` is intentionally unchanged — the version-bust solves the freshness problem without slowing down hot pages. `updatedAt` already lived on both `bookListDTO` and `bookDetailDTO`, so no backend wire change was needed. Locked in by `web/src/components/__tests__/BookCover.test.tsx` ("cache bust" cases — bust derivation, fallback to `book.id` when `updatedAt` missing, URL changes when `updatedAt` advances), `web/src/__tests__/cover-cache-bust.test.tsx` (contract test that scans every TSX/JSX/TS/JS file for hand-rolled `/api/books/{id}/cover` URLs without `?v=`), and the "Fix 2 invalidation" describe block in `web/src/components/__tests__/EnrichmentPanel.test.tsx` (asserts the three invalidations on apply success). Skill update in `.llm/skills/metadata-enrichment-ux.md` documents the cache-bust contract under "Cover image cache bust (Fix 2)".
- Cover routing for enriched physical books. When a user picked an Open Library / Google Books / Library of Congress cover via the Metadata Enrichment panel, the URL was written into `coverImagePath` (the Calibre-relative path column) instead of `coverImageUrl`; the cover handler at `/api/books/:id/cover` then tried to resolve the URL string against the active Calibre library root and 404'd forever. Affects every physical book ingested via LibraryThing or manual entry that has no Calibre file. The new `routeCoverValue` helper (`web/src/lib/cover-routing.ts`, pure / testable) splits a single user-picked cover value across `coverImageUrl` (URL-shaped) vs `coverImagePath` (everything else) — same validity criteria as the cover handler at `internal/api/books.go` (scheme http/https, non-empty host, no Opaque). The EnrichmentPanel apply path calls the helper and writes BOTH fields (the non-chosen field is `null`, not `undefined`, so the backend interprets the PUT as "drop this column"). Defense in depth: a backend mirror `routeCoverFieldsForUpdate` reroutes any PUT that lands a URL in `coverImagePath` to `coverImageUrl`, so CLI / scripts / alternate UIs get the same protection — an explicit `coverImageUrl` set wins. The Update handler now returns the same `bookDetailDTO` shape as `GetByID` (publisher, series, formats, editions, hasCover) so React Query mutation cache writes don't strip those fields. Locked in by `web/src/lib/__tests__/cover-routing.test.ts` (helper contract — URL / path / empty / opaque / scheme-relative / file-scheme), the "Fix 3" describe block in `web/src/components/__tests__/EnrichmentPanel.test.tsx` (panel writes both fields on apply), and `internal/api/cover_url_routing_contract_test.go` (PUT URL into path → reroutes; explicit URL wins; legitimate path preserved). Skill update in `.llm/skills/metadata-enrichment-ux.md` documents the new routing as the canonical pattern; the previous `coverUrl → coverImagePath` invariant is replaced.
- Supervisor sidecar unix socket at `/run/lit-ledger/supervisor.sock` is now reachable from the lit-ledger main container. Previously, each Dockerfile created its runtime group with `addgroup -S` (build-time-random gid); the two gids never matched, so the main container's `appuser` could not enter the `0o770` socket directory the supervisor owns and the auto-host path surfaced `dial unix /run/lit-ledger/supervisor.sock: no such file or directory`. Both `docker/Dockerfile` and `docker/Dockerfile.supervisor` now declare `ARG RUNTIME_GID=1100`, create a `runtime` group at that explicit gid, and add their service users to it; the supervisor chowns `/run/lit-ledger` to `supervisor:runtime`. `docker/docker-compose.yml` forwards `RUNTIME_GID` as a build arg to BOTH services. Locked in by `scripts/lint-runtime-gid-shared.sh` (wired into pre-push and `make agent-workflow-checks`) which asserts matching ARG defaults across both Dockerfiles, `addgroup -g "${RUNTIME_GID}" runtime` consumption, and the compose forward to both services. **Operator action when upgrading**: if the supervisor socket is unreachable after pulling this change, the named volume holds the stale (random) gid ownership — run `docker volume rm lit-ledger_supervisor-socket` once before `docker compose up --build`.
- /api/loans now accepts `?limit=` and `?offset=` pagination params (previously rejected). Restores the dashboard's Active Loans + Recent Loans cards.
- Dependabot auto-merge workflow (`.github/workflows/dependabot-auto-merge.yml`) now skips cleanly for non-Dependabot branches instead of emitting a failing workflow run on every human PR. Previously, the `workflow_run` trigger listened to every CI completion with no branch filter; a non-Dependabot PR would dispatch the `enable-auto-merge` job, run the "Resolve PR from completed CI run" step, and exit 1 with `PR is not authored by dependabot[bot]`, producing a visible "failed" workflow run entry per human PR. Two new filters now suppress these: (1) `on.workflow_run.branches: ['dependabot/**']` filters triggering runs by head-branch glob before any job is dispatched (primary mechanism — non-matching CI completions never create a workflow run here), and (2) the `enable-auto-merge` job-level `if` additionally calls `startsWith(github.event.workflow_run.head_branch, 'dependabot/')` as defense-in-depth so the job skips cleanly via GitHub's native skip mechanism if the branches filter is ever misconfigured. The existing explicit author / label / fork / base-ref guards inside the "Resolve PR" step REMAIN as exit-1 failures — those represent real integrity violations on a branch that should have been Dependabot's and must fail closed. Locked in by new assertions in `scripts/workflow-contracts.test.sh`.
- `scripts/lib/contract-assertions.sh` now passes every awk regex pattern via `ENVIRON[...]` (`VAR=val awk 'BEGIN{pat=ENVIRON["VAR"]} …'`) instead of `-v pat=…`, because gawk 5.2.x (Ubuntu 24.04's default awk) strips unrecognised backslash escapes from `-v` variable assignments — `\[` silently collapsed to `[`, which stopped `assert_guard_has_nonzero_exit` and `assert_line_followed_by_pattern` from literalising regex metacharacters in caller-supplied patterns and caused a class of CI failures that did not reproduce locally under mawk. `ENVIRON[...]` preserves the raw bytes across both dialects. Surfaced only on the `dev-script-reliability` workflow job (ubuntu-latest, gawk by default); Alpine- / mawk-based shells were unaffected.
- `scripts/lib/contract-assertions.sh` grew a new `awk-error` structured-failure kind so any non-zero awk exit is now captured with stderr into `CONTRACT_FAILURES` instead of collapsing into the "no match" branch — symmetric with the existing `grep-error` discriminator and closing the same fail-open shape for awk-driven scanners (`assert_guard_has_nonzero_exit`, `assert_line_followed_by_pattern`, the scope-aware awk scanners in `scripts/workflow-contracts.test.sh`).
- `scripts/contract-assertions-lib.test.sh` now re-execs itself once per installed awk flavor (gawk + mawk) via a PATH-prepended shim in `_detect_awk_and_run`, and hard-fails the run if `CI=true` / `GITHUB_ACTIONS=true` but only one flavor is on PATH — the invariant is OS-scoped to `ubuntu-latest` where both binaries are available. Eleven new scenarios exercise ENVIRON-passing preservation across backslash-heavy patterns, `awk-error` fail-closed capture, and the diagnostic content of both kinds. All 86 self-test checks pass under both flavors.
- Caller-side rc discriminator for `assert_pattern_in_block` (`scripts/lib/contract-assertions.sh`, `scripts/makefile.test.sh`, `scripts/build-artifacts.test.sh`) is now exhaustive: a new DRY wrapper `contract_check_pattern_in_block` funnels every call through a single case-statement that records a structured `pattern` failure on rc=1, leaves `grep-error` in place on rc=2, AND records a structured `helper-invariant` failure on any rc outside {0,1,2} — closing the silent fall-through hole where rc=127 (helper missing / unresolved, e.g. a source refactor that broke the symbol) would emit `command not found` on stderr while the test still printed PASS and exited 0. All 7 call sites that previously hand-rolled a 3-branch `if/elif` idiom (5 in `scripts/makefile.test.sh`, 2 in `scripts/build-artifacts.test.sh`) now use the one-line wrapper, and `scripts/build-artifacts.test.sh` additionally drops its bespoke `fail`/`contract_finish` branching so every recipe-body drift accumulates into `CONTRACT_FAILURES` and is reported together by a single `contract_finish` at the end rather than hard-exiting on the first violation. Locked in by four new self-test scenarios in `scripts/contract-assertions-lib.test.sh`: (23) wrapper present path records zero failures, (24) wrapper absent path auto-records a `pattern` failure with the caller-supplied needle + description, (25) wrapper grep-error path does not double-record on top of the inner helper, and (26) — the critical F-1 closure — a subshell shim that forces `assert_pattern_in_block` to `return 127` proves the wrapper's else-arm records a `helper-invariant` failure carrying `rc=127`, the caller-supplied needle, description, and file path. A planted-regression drill confirms that without the else-arm recording, scenario 26 fails with "expected '1', got '0'" — a bare pass-through silently ate the observation.
- Contract-assertion helpers (`scripts/lib/contract-assertions.sh`) now treat `grep` exit status 2+ as a structured `grep-error` contract failure instead of silently conflating it with "no match" (exit 1). Previously, an invalid regex passed to `assert_absent_pattern_in_file` would exit 2 and collapse into the "pattern absent" branch, silently passing the check no matter what the file contained — a fail-open regression hole. The library now funnels all grep invocations through `_contract_run_grep_presence`, which captures stderr, returns distinct 0/1/2 states, and records a structured failure carrying the exit status and first line of stderr on error. A new `assert_pattern_in_block` helper is exposed from the library for block-scoped presence assertions (Makefile recipe bodies, build recipes) so test scripts no longer need bespoke `grep -Eq ... | ...` pipelines that would silently swallow exit 2. Named symmetrically with `assert_pattern_in_file` so the block-scoped and file-scoped presence checks follow the same public naming convention; the earlier working name `grep_eq_block_check` leaked a grep implementation detail into the API surface and did not follow the `assert_*` / `contract_*` prefix convention used by every other public helper. The same fail-closed discrimination was applied to `grep -c ... || true` counts in `scripts/dependabot-contracts.test.sh` (plus an `^[0-9]+$` integer guard on the count outputs), to `grep`-based helpers in `scripts/hook-preflight-contracts.test.sh` (with an EXIT drain trap so accumulated `CONTRACT_FAILURES` cannot be silently dropped on a `fail()`-triggered non-zero exit), `scripts/makefile.test.sh`, `scripts/build-artifacts.test.sh`, `scripts/docker-compose.test.sh`, `scripts/byte-size-units.test.sh`, `scripts/sqlite-dsn-contracts.test.sh`, `scripts/private-dir-permissions.test.sh`, and `scripts/api-response-write-errors.test.sh`. `scripts/build-artifacts.test.sh` and `scripts/makefile.test.sh` now route every recipe-block presence check through `assert_pattern_in_block` for consistency. Pinned by a new self-test `scripts/contract-assertions-lib.test.sh` that exercises invalid-regex, missing-file, happy-path, and permission-denied scenarios across every public assertion helper — including full branch coverage of `assert_line_followed_by_pattern` (inside-window, inline, anchor-missing, outside-window, countdown-reset, missing-file+suppression), `assert_guard_has_nonzero_exit` (satisfied/drift/nested/guard-missing), `contract_record_failure` direct-invocation format, and missing-file suppression for the guard/line helpers. `scripts/workflow-contracts.test.sh` also grew a scope-aware awk scanner that anchors the `branches: ['dependabot/**']` and `startsWith(workflow_run.head_branch, 'dependabot/')` assertions inside the `on.workflow_run:` and `enable-auto-merge:` `if:` regions respectively (so a comment mention elsewhere cannot satisfy them), plus a multi-line `if/then` regression fence that rejects the non-single-line shape `assert_guard_has_nonzero_exit`'s inline detector cannot recognise. The scope-aware awk scanners (workflow_run branches, enable-auto-merge `if:`, multi-line-if inside run blocks) now rely on two explicit `assert_pattern_in_file` guards that pin the dependabot workflow to 2-space top-level indent at `workflow_run:` / `enable-auto-merge:` — the scanners use literal `` `^  ` `` / `` `^    ` `` prefixes (POSIX awk ERE interval quantifiers are not portable across gawk / mawk / bwk), so a reformat to 4-space indent would silently disable them without these guards. The multi-line-if `leading_spaces()` awk function now normalizes tab characters to two spaces before counting so a tab-indented line (YAML editor auto-conversion) does not return 0 and silently close the surrounding run block. The new `assert_pattern_in_block` helper also grew its own self-test coverage in `scripts/contract-assertions-lib.test.sh` for all three exit-code branches (present/absent/grep-error) with direct `CONTRACT_FAILURES` inspection — a regression that re-conflated exit 2 with exit 1 in this helper is now caught by four distinct assertions, not lucky downstream invalid-regex detection. Dispatched from `scripts/preflight-agent-contracts.sh` whenever the shared library or its self-test changes, so the fail-closed behavior cannot regress unnoticed.
- Dependabot auto-merge workflow concurrency group now serializes per-PR across both `pull_request_target` and `workflow_run` event triggers. The previous fallback (`github.event.pull_request.number || github.event.workflow_run.id`) used the per-run `workflow_run.id`, which made concurrent CI re-runs of the same PR land in distinct concurrency groups and race. The new fallback chain uses `github.event.pull_request.number`, then `github.event.workflow_run.pull_requests[0].number`, then `github.event.workflow_run.head_branch`, terminating on `github.run_id` to avoid the empty-string group-collision pitfall documented in `actions/runner#2463`. Locked in by new assertions in `scripts/workflow-contracts.test.sh`.
- `.github/dependabot.yml` now removes schema-invalid wildcard `ignore.versions` prerelease rules (for example `"*-beta*"`) that caused Dependabot config parse failures across multiple ecosystems. The regression fence in `scripts/dependabot-contracts.test.sh` now enforces absence of those invalid wildcard literals while preserving ecosystem coverage and docker-compose updater invariants. The same contract still fails if `web/package.json` or root `package.json` declares any pre-release version token (case-insensitive) in any dependency map (`dependencies`, `devDependencies`, `peerDependencies`, `optionalDependencies`, npm `overrides`, yarn `resolutions`).
- `FS_BROWSE_ROOTS` parsing now delegates to `filepath.SplitList` instead of `strings.Split` on `filepath.ListSeparator`. `SplitList` honors Windows' quoted-path convention (`"C:\Program Files";D:\data`) so directories containing the list separator are no longer truncated mid-path; Unix-colon behavior is unchanged. Enforced going forward by the new rule-22 contract test (`internal/testutil/walker_and_splitlist_contract_test.go::TestListSeparatorSplitContract`), which AST-scans for `strings.Split(..., string(filepath.ListSeparator))` and resolves aliased / dot-imported shapes via `testutil.ImportLocalNames`.
- Unpaginated-endpoint rejection errors for `offset` / `limit` now emit key-specific operator `Detail`: the `offset` case keeps `"drop the offset param or use 0"` (the guard treats `offset=0` as absent), and the `limit` case now says `"drop the limit param (limit is not supported)"` instead of the previous combined string that misleadingly suggested `limit=0` was valid. The wire-visible `Message` and 400 status are unchanged; the `Detail` is logged server-side only. Locked in by `TestRejectPaginationKey_DetailIsKeySpecific` in `internal/api/response_pagination_reject_test.go`.
- `ApplyDataDirOverride` now correctly follows the override when `DataDir` is relative (e.g. the default `"data"`) and `DBPath` is absolute (or vice versa). The previous `dbPathIsUnderDir` implementation called `filepath.Rel` directly and silently returned `false` on the "one abs, one rel" error, stranding the DB under the old DataDir on override. The helper now `filepath.Abs`-normalizes both inputs, propagates any Abs errors up to the caller with operator context, and delegates the containment check to a new `internal/pathutil.HasPathPrefix` that also case-folds on Windows/Darwin — so `DataDir="C:\\Data"` + `DBPath="C:\\data\\lit-ledger.db"` now correctly detects the implicit anchoring on NTFS/APFS. The new leaf package `internal/pathutil` centralizes path-normalization + containment for both `internal/config` and `internal/services/filesystem_service.go`; the GOOS decision lives in a pure `normalizeKeyForGOOS` / `caseInsensitiveGOOS` pair that gets all three GOOSes exercised from Linux CI. Locked in by `TestNormalizeKey`, `TestNormalizeKeyForGOOS`, `TestCaseInsensitiveGOOS`, `TestHasPathPrefix`, `TestHasPathPrefixRelativeRootResolvesAgainstCWD` (all in `internal/pathutil/pathutil_test.go`), `TestApplyDataDirOverrideFollowsAbsoluteDBWhenPreviousDataDirRelative`, and `TestDBPathIsUnderDir` (all in `internal/config/config_test.go`; `t.Chdir` subtests canonicalize via `os.Getwd()` post-Chdir to stay deterministic under macOS's `/private/var` symlink expansion).
- `ListResponse` endpoints that do not paginate via offset/limit now return `400 Bad Request` when a client supplies those query params, instead of silently dropping them while the response claimed `offset=0`. The engine-branch endpoint `GET /api/books/:id/recommendations?engine=<id>` rejects non-zero `offset` (`limit` validation unchanged). The following fully-unpaginated endpoints reject both `offset` and `limit`:
  - `GET /api/books/:id/formats`
  - `GET /api/books/:id/metadata-sources`
  - `GET /api/books/:id/personal-recommendations`
  - `GET /api/books/source-counts`
  - `GET /api/calibre/books/:bookId/versions`
  - `GET /api/calibre/libraries`
  - `GET /api/calibre/libraries/:libraryId/schedules`
  - `GET /api/calibre/overlap`
  - `GET /api/categories`
  - `GET /api/config`
  - `GET /api/contacts/:id/loans`
  - `GET /api/contacts/:id/personal-recommendations`
  - `GET /api/discover/awards/lists`
  - `GET /api/fs/roots`
  - `GET /api/loans`
  - `GET /api/push/devices` (registered only when SNS is enabled)
  - `GET /api/push/subscriptions`
  - `GET /api/recommendations/providers`
  - `GET /api/source-configs`
  - `GET /api/source-connectors`
  - `GET /api/sources`
  - `GET /api/sync/configs`
  - `GET /api/tags`

  `offset=0` is still accepted on offset-rejecting endpoints (matches the documented default). Enforced repo-wide by a new AST-based contract test (rule #20 in `.llm/context.md`, `internal/api/pagination_contract_test.go`).

- Every SQLite read-only open path now accepts `file:` URI inputs end-to-end, fixing a latent regression where `NewReader`, `OpenReadOnly`, `checkIntegrity`, and `vacuumInto` would fail the up-front `os.Stat` guard on any URI input even though `buildFileURI`'s pass-through branch has long declared URI support. Added `dbpkg.ResolveLocalDBPath` / `dbpkg.StatLocalDBPath` (with unexported `resolveLocalDBPath` / `statLocalDBPath` siblings): `ResolveLocalDBPath` extracts a plain filesystem path from a `file:` URI (percent-decoded, localhost-host tolerant, drive-letter strip gated on `runtime.GOOS == "windows"` so a Unix path like `/a:/foo` is not misclassified) and rejects opaque URIs (`file::memory:`, `file:mydb`), SHM / memory DSN query forms (`file:?mode=memory`), non-local hosts, and empty paths; `StatLocalDBPath` composes `ResolveLocalDBPath` with an `os.Stat` + regular-file guard and produces `"%q does not exist"` / `"%q is not a regular file"` messages that preserve the exact substrings existing callers rely on. All four stat-before-open call sites (`NewReader`, `OpenReadOnly`, `checkIntegrity`, `vacuumInto`) resolve the input path once and then forward the normalized local path to `BuildFileURI`, which re-encodes it as a canonical file URI for the DSN — the round trip is user URI → local path → canonical file URI, with the normalized path used consistently for both the stat check and the DSN build. A new source-level contract test (`internal/db/stat_before_open_contract_test.go`, AST-based per rule #17) walks every non-test, non-vendor, non-web production Go file under the repo root — not just a hardcoded package list — and fails when any function pairs `BuildFileURI` with `sql.Open` without a preceding `StatLocalDBPath` / `statLocalDBPath` call. The only exemption is function-level: `internal/db/db.go :: NewDB`, the DB bootstrap that legitimately creates the file (paired with `os.MkdirAll`, not stat). Any other function in `db.go` — present or future — remains subject to the rule (rule #18 in `.llm/context.md`). Locked in by `TestResolveLocalDBPath` (including a drive-letter OS-dependency subtest and a `file:?mode=memory` rejection case), `TestStatLocalDBPath` (including `file://<tmpdir>/db` round-trip), `TestNewReader/file:// URI accepted`, `TestOpenReadOnlyAcceptsFileURI`, `TestCheckIntegrityAcceptsFileURI`, `TestVacuumIntoAcceptsFileURISource`, and `TestStatLocalDBPathPrecedesSQLOpenWithBuildFileURI`.
- `BookFormatRepository.Replace` atomic-rollback guarantee is now pinned by a dedicated test: when a mid-transaction INSERT fails (e.g. a duplicated `(book_id, format)` pair in the input slice), the pre-Replace rows survive unchanged. Previously only documented in the function comment. `BookFormatRepository.GetByBookAndFormat` also gains a sentinel-check test that verifies `errors.Is(err, db.ErrNotFound)` on a missing row, and `ListByBook`'s "stable ordering" guarantee is widened to a 5-format reshuffle table-driven test. Locked in by `TestBookFormatRepository_ReplaceIsAtomicOnInsertFailure`, `TestBookFormatRepository_GetByBookAndFormatReturnsErrNotFound`, and `TestBookFormatRepository_ListByBookAlphabeticalRegardlessOfInsertOrder`.
- Runtime log-forging hardening: formatted log calls in runtime Go code now quote dynamic string fields (using `%q` instead of raw `%s`), including recommendation-engine query logging and related API/runtime call sites. Added `internal/api/log_format_contract_test.go` + unit coverage to enforce that runtime formatted logs do not use raw `%s` and do not use non-constant format strings. Panic recovery paths now emit panic header + stack in a single log write to keep stack traces readable without cross-goroutine interleaving.
- `internal/api/filesystem_nil_guard_test.go` no longer uses brittle lexical function chunking; it now parses `filesystem.go` with `go/parser`/AST and enforces nil-guard semantics (including return shape and guard-before-dereference ordering) for `Browse`, `Stat`, and `Mkdir`.
- `POST /api/calibre/libraries/:libraryId/schedules` now returns 409 Conflict atomically under concurrent duplicate requests. The previous read-then-upsert implementation had a TOCTOU window where two concurrent POSTs for the same `(library_id, kind)` pair could both observe "no row" and both succeed. The handler now routes through a new `CalibreRepository.CreateSchedule` method that issues a plain `INSERT` and maps the SQLite UNIQUE violation to a new `db.ErrDuplicate` sentinel, which `handleError` translates to 409. Locked in by `TestCalibreScheduleCreateIsRaceFree` (20 concurrent POSTs converge on exactly one 201 and 19 409s).
- `PUT /api/config/:key` validation errors for `data_directory_override` and `calibre_enabled` now carry `Field: "value"` (matching the JSON body field on `setConfigRequest`) instead of the URL path's config key. The config key is still surfaced via the error `Message` so operators see which key failed. Clients can now bind the error back to the body field reliably. Locked in by `TestConfigValidatorFieldIsValueNotKey`.
- `calibre.Reader.GetBookRating` is now deterministic when a Calibre book carries multiple `books_ratings_link` rows. Production Calibre enforces at most one link row per book in practice, but the SQLite schema UNIQUE is `(book, rating)` rather than `(book)` alone, so a corrupted or nonstandard DB could legally contain multiple rows and the old query returned whatever the planner scanned first. The new query adds `ORDER BY brl.id DESC, r.id DESC` before `LIMIT 1` as defense-in-depth, guaranteeing callers see the same value on every read regardless of DB pathology. `db.BookRepository.FindByWorkKey` / `FindByISBN` / `FindByTitleAndAuthor` likewise gain a deterministic `ORDER BY id ASC`. A new contract test (`TestSQLLimitRequiresOrderBy` in `internal/db/sql_limit_order_contract_test.go`) walks every non-test Go file under `internal/` and fails when a string literal contains `LIMIT` without a paired `ORDER BY`, with a narrow substring-keyed allowlist (plus stale-entry detection) for the two provably-deterministic builder-pattern queries. Locked in by `TestReader_GetBookRating_DeterministicWithMultipleLinks` (100-iteration stability loop) and `TestSQLLimitContractRegexSmoke`.
- `GET /api/books/:id/recommendations?engine=<id>&limit=<n>` now truncates the response slice to `limit` before responding so `meta.limit` is an honest upper bound on `len(data)`. The clamp is enforced at two layers: `recommendations.Engine.Suggest` applies `req.Limit` to both the single-provider dispatch and the `AllProvidersID` fan-out (and `fromAllProviders` clamps on its own boundary so legacy callers are also safe), and the handler re-clamps via a generic `clampSlice[T]` helper as defence-in-depth. Previously a provider that ignored `req.Limit` (or a fan-out combining N providers × `limit` entries each) could push the returned slice past `meta.limit` and amplify payload size / LLM cost. `req.Limit <= 0` is still treated as "unbounded" to match existing Provider semantics. `DedupResults` and `Recommend` now use `sort.SliceStable` so tied scores (TasteDive and Awards emit literal-constant scores, so tie runs are the common case) preserve fan-out iteration order and the `results[:limit]` truncation is deterministic across runs. The `ListResponse` / `ListMetadata` docstrings now codify the `len(Data) <= Meta.Limit` invariant for every list endpoint. Locked in by `TestClampSlice` (9-case generic-helper contract including nil / empty / at-limit / over-limit / non-positive-limit branches), `TestEngine_Suggest_ClampsOverReturningProvider`, `TestEngine_Suggest_ClampsFanOut`, `TestEngine_Suggest_ClampsTiedScoresDeterministic` (20-iteration stable-sort + clamp determinism pin), `TestEngine_Suggest_NonPositiveLimitUnbounded`, and the `handler truncates oversize provider response` subtest in `TestRecommendationsEngineParamLimitValidation`.
- `BookFormatRepository.Replace` now writes `SizeBytes` verbatim (including `0`) instead of translating `0` to SQL NULL on the way in. The read path already collapsed SQL NULL back into `SizeBytes == 0` via `sql.NullInt64`, so the prior "store NULL for zero" branch was observably dead code whose only effect was to make the `BookFormat` docstring claim a round-trip distinction the code did not actually preserve. The shared contract is now explicit in the model doc: `SizeBytes == 0` means "size unknown or zero-byte file" and callers plus the web UI (`fmt.sizeBytes ?` truthy check) treat it uniformly. Legacy NULL rows continue to scan as `0` with no deploy-time backfill required. Locked in by `TestBookFormatRepository_SizeBytesRoundTrip` (zero-case through max-int64 boundary) and `TestBookFormatRepository_LegacyNullSizeBytesScansAsZero`.
- `buildFileURI` now passes `file:`-scheme inputs through verbatim and merges any caller-supplied pragma query string on top of the existing query. Previously a caller that passed an already-formed URI like `file:///tmp/app.db` or `file::memory:` would have had `filepath.Abs` run over it and the output mangled into `<cwd>/file:/tmp/app.db` or similar. Locked in by `TestBuildFileURIAcceptsFilePrefix`.
- `buildFileURI` now correctly treats Windows drive-relative paths (`C:foo`) as relative and routes them through `filepath.Abs`. Only `C:/foo` and `C:\foo` are true absolute drive-letter paths; the old `len(path)>=2 && path[1]==':'` heuristic falsely classified `C:foo` as absolute and emitted a malformed URI without a separator between the drive letter and the filename. Locked in by `TestBuildFileURIWindowsDriveRelative`.
- `OpenReadOnly` now `os.Stat`s the target path up front and returns a clear error for ENOENT or non-regular-file inputs before touching the SQLite driver. Previously modernc.org/sqlite would silently create an empty file even in `mode=ro`, masking missing-file bugs and leaving 0-byte artifacts on disk. The public doc comment also no longer asks callers to stat first, since the helper does it internally. Locked in by `TestOpenReadOnlyRejectsNonExistentPath`, `TestOpenReadOnlyRejectsNonRegularFile`, `TestOpenReadOnlyDoesNotCreateFile`, and `TestOpenReadOnlyOpensExistingFile`.
- `POST /api/admin/reattribute-source` now accepts RFC3339 timestamps without a timezone suffix (e.g. `2026-01-01T12:34:56`) and interprets them as UTC, matching the endpoint's documented contract. Previously `parseReattributeDateWithFlag` only accepted full-RFC3339 and bare `YYYY-MM-DD`, so the doc comment's "with or without timezone" claim was a lie. The error message for invalid input now accurately lists all three accepted shapes. Locked in by `TestParseReattributeDate` (table-driven) and `TestParseReattributeDateEnd_ZoneLessRFC3339`.
- New migration `022_editions_canonical_format.sql` repairs and hardens the `editions` table for the new canonical-format contract in a strict four-step order that survives real production collision states: (1) DROP the old partial UNIQUE index `editions_unique_bst` FIRST so the follow-up mutations cannot trip it, (2) dedup rows that would collide under the new canonical expression `COALESCE(NULLIF(TRIM(format), ''), 'other')`, keeping the row with a non-NULL `external_id` first, then the oldest `created_at`, then the smallest `id` as a deterministic tiebreaker, (3) backfill NULL / empty / whitespace-only `format` values to the sentinel `'other'`, (4) CREATE the new partial UNIQUE index with the canonical expression. The previous ordering (backfill-then-drop-then-recreate) would UNIQUE-fail on DBs where migration 021 had already inserted an `'other'` row for the same `(book_id, source_id)` tuple, locking the server out on restart. Combined with the runtime `canonicalEditionFormat` helper, this eliminates the class of duplicate-row bug where a legacy NULL/whitespace-format row coexisted with a new upsert's `'other'`-canonicalized row for the same `(book_id, source_id)` tuple. `EditionsRepository.UpsertByBookSourceFormat` fallback SELECT uses the same canonical expression so legacy rows resolve correctly. `is_physical` is documented as immutable-at-first-write on the upsert path, matching the existing `external_id` / `created_at` contract. Locked in by `TestMigration022BackfillsEmptyFormats`, `TestMigration022UniqueIndexCollapsesCanonicalFormats`, `TestMigration022DedupCollisions`, `TestUpsertLocatesLegacyRowAfterCanonicalBackfill`, and `TestUpsertByBookSourceFormatIsPhysicalImmutable`.
- `EditionsRepository.Create` now rejects empty or whitespace-only `source_id` with a validation error, closing the loophole where callers could bypass the idempotency discipline enforced by `UpsertByBookSourceFormat` by writing directly via `Create` with an empty source. Create also canonicalizes format through the same `canonicalEditionFormat` helper as the upsert path. Locked in by `TestEditionsRepositoryCreateRejectsEmptySourceID`.
- `FilesystemHandler.Browse` / `Stat` / `Mkdir` now add defensive nil-pointer guards after each `FilesystemService` call and route a surprise-nil through `handleError` instead of panicking on `*resp` / `*entry`. The service never returns `(nil, nil)` today, but a future regression would otherwise surface as an opaque 500 with no audit-log context. Locked in by `TestFilesystemHandlerNilGuardContract`.
- `.llm/skills/calibre-multi-library.md` now documents the per-library schedule CRUD API correctly: `POST /api/calibre/libraries/:libraryId/schedules` accepts `kind` in the JSON body (not the path), matching the actual router wiring. The `:kind` path parameter is validated only on `PUT` / `DELETE`.
- `EditionsRepository.UpsertByBookSourceFormat` no longer fails under concurrent syncs. The previous SELECT-then-INSERT path had a TOCTOU race where two callers could both observe no row and then collide on the partial UNIQUE index; the new path uses `INSERT OR IGNORE` plus a fallback SELECT so concurrent callers converge on the same edition id. Idempotent re-runs are preserved.
- SQLite DSN construction now produces canonical `file:` URIs cross-platform. EVERY read-only or writable SQLite open path in the codebase now routes through the shared `buildFileURI` helper (exposed as `db.BuildFileURI` for sibling packages): `NewDB`, `OpenReadOnly`, the Calibre `NewReader`, the backup engine's `checkIntegrity`, and the mega-library `vacuumInto`. The helper percent-encodes special characters (spaces, `?`, `#`), normalizes Windows backslashes to forward slashes, prefixes a leading slash before Windows drive letters, and resolves relative paths via `filepath.Abs`. Previously these latter three paths concatenated `dbPath + "?..."` directly and produced malformed DSNs for any path containing a reserved URI character (which are legal filesystem paths on every OS we support). Every read-only open path that expects a pre-existing file (the Calibre reader and both backup helpers) now also `os.Stat`s the target up front and returns a clear error for ENOENT / non-regular-file inputs before handing the path to modernc.org/sqlite, which would otherwise silently create an empty 0-byte file. Locked in by `TestBuildFileURI` + `TestBuildDSNRoundTripAcceptsRelativePath` + `TestBuildDSNWindowsPathProducesCanonicalURI`, plus new `TestNewReader/path with space`, `TestCheckIntegrityRoutesThroughBuildFileURI`, `TestCheckIntegrityRejectsMissingPath`, `TestVacuumIntoRoutesThroughBuildFileURI`, and `TestVacuumIntoRejectsMissingSource`.
- `PUT /api/config/calibre_enabled` now only accepts `"true"` or `"false"` (case-insensitive). Previously `strconv.ParseBool` silently accepted `"1"`, `"t"`, `"TRUE"`, `"yes"`, etc., which contradicted the documented contract. The stored value is normalized to lowercase. Wizard step writes to the same key enforce the same contract.
- `GET /api/books/:id/recommendations?engine=<id>&limit=<n>` now returns `400 Bad Request` for non-integer, zero, or negative `limit` values and clamps oversized values to `MaxLimit` (1000). Previously, invalid input was silently replaced with the default and unbounded limits fanned out to live provider calls, creating a resource-amplification vector. Other paginated endpoints keep their lenient `parsePagination` semantics by design; only the provider-fanout path is strict.
- `deprecatedPrefixHeader` middleware now uses `Header().Add("Link", ...)` instead of `Set`, so pagination / preload-hint Link headers emitted by handlers or upstream middleware are preserved rather than clobbered.
- Startup-time "no such table" heuristic in the data-directory-override peek now matches the exact `"no such table: app_config"` phrase instead of any string containing `"no such table"`, so unrelated schema errors surface properly instead of being swallowed as "no override set".
- `OpenReadOnly` function doc comment no longer claims the DSN disables WAL journaling — it does not, and the behavior is intentional so WAL-mode databases can be read.
- Calibre sync now persists Language, Rating, Publisher (`books.publisher_id`), and Series (`books.series_id` + `books.series_position`) alongside authors and tags, closing long-standing metadata gaps on `/books/:id`. Series position 0 (prequel marker) is now persisted correctly rather than being silently dropped.
- LibraryThing TSV import: routed `Summary` to the new `books.summary` column (previously misrouted to `description`), filtered purely-numeric LibraryThing work IDs out of the tag list (the `1586826`-as-tag bug), and now populates Summary, Rating, Publisher, Series, Page Count, Cover URL, Language, and parsed Publication Date on each imported book. A publisher name landing in the legacy LibraryThing "Publication" column no longer poisons `books.publication_date` (fallback now requires a year-shaped prefix). Rating parsing rejects `NaN`, `+Inf`, `-Inf`, `+3`, `3e0`, `3.`, `.5`, and other malformed inputs that strconv.ParseFloat would otherwise accept. Series parsing now also recognises `Series Name #N`, `Series Name Book N`, and `Series Name Vol./Volume N`. Duplicate ISBNs emitted by LibraryThing (same ISBN with and without dashes) are de-duplicated so per-book identifier inserts no longer trip UNIQUE constraints.
- LibraryThing import now creates an author link for every book (previously, rows with empty structured-author columns silently lost the `books.author` relationship). The parser now accepts `Author (First, Last)`, `Author (Last, First)`, `Author`, `Primary author`, and the semicolon-separated `Authors` plural column, normalizes "Last, First" to "First Last", and deduplicates across columns case-insensitively. A synthetic "Unknown Author" is linked when no author column can be parsed.
- Historical LibraryThing imports where source fell back to `manual` are now reattributed to `librarything` via migration 016, using timestamp-window matching against `import_history` rows. Idempotent; only touches rows still tagged `manual`.
- Calibre library sync failed with `SQL logic error: no such column: b.isbn` because real Calibre databases do not have an `isbn` column on the `books` table (ISBNs live in the `identifiers` table). Queries no longer reference the non-existent column. Full Calibre identifier ingestion (copying ISBN/Amazon/Goodreads IDs from Calibre's `identifiers` table into lit-ledger) remains a follow-up.
- Calibre sync also queried `b.lccn` which does not exist on real Calibre books; removed. LCCN identifiers now read from the `identifiers` table like ISBN (`type='lccn'`). The canonical-schema drift test in `internal/calibre/schema_drift_test.go` (rebuilt against the real upstream Calibre schema, synced to `kovidgoyal/calibre@d992305`) now catches any future reference to a non-existent `books` column.
- Tailwind v4 regression where buttons and links did not show the pointer cursor; added a global base-layer rule plus explicit `cursor-pointer` on the shared Button primitive.

- Books ingested via Calibre sync, ebook-sync events, CSV/JSON/LibraryThing imports, and manual creation now carry a correct, persisted `source` value; source can be surfaced in lists, filters, and dashboards without join-table archaeology.
- Migration 012 backfills `source='calibre'` for books mapped to Calibre libraries and `source='ebook_sync'` for books linked via `ebook_sync_events.book_id`; unattributed rows retain the `manual` default.
- Setup wizard completion no longer flashes between pages or lands on an empty screen.
- Corrected SQLite constraint error classification when errors are wrapped with errors.Join so API responses map to the right conflict/bad-request codes.
- Standardized runtime SQLite DSNs on modernc pragma parameters for Calibre reads, backup integrity checks, and VACUUM INTO busy-timeout handling.

### Security

- **`govulncheck` is now a required CI gate via `make check-vuln`** + `scripts/run-govulncheck.sh`. The `vulncheck-backend` job in `.github/workflows/ci.yml` is required by the aggregate `ci-success` gate, installs `golang.org/x/vuln/cmd/govulncheck` pinned to the immutable commit SHA underlying the v1.3.0 tag (`0782b76014f15f24e22a438f30f308df42899ba1`) so a moved tag or hostile module-proxy cache cannot swap the binary, and the wrapper forces `GOTOOLCHAIN=auto` so the patched stdlib in `go.mod`'s `toolchain` directive is the one analysed even when the host runtime is older. The wrapper FAILS CI on any un-suppressed called vulnerability and ships a `vulncheck-report.txt` artifact (14-day retention) for post-mortem auditing; bare-import (uncalled) findings are filtered before suppression matching. The `.llm/skills/validate-before-commit.md` gate list now includes `make check-vuln`.
- **Toolchain bump to Go 1.26.4** eliminates called stdlib vulnerabilities
  reported by `govulncheck`, including the Go 1.26.4 fixes for
  `crypto/x509` hostname verification (GO-2026-5037) and `net/textproto`
  error escaping (GO-2026-5039). `docker/Dockerfile` and
  `docker/Dockerfile.supervisor` now build with `golang:1.26.4-alpine`.
  `go.mod`'s `go` directive stays at `1.26.0` (the existing
  `scripts/go-mod-version.test.sh` contract forbids non-zero patch versions
  there); the `toolchain go1.26.4` directive plus `GOTOOLCHAIN=auto` is what
  drives the patched compiler. The CI build matrix no longer depends directly
  on `vulncheck-backend`; the aggregate `ci-success` gate still requires both,
  while successful build artifacts can run in parallel with vulnerability
  scanning and remain available when the scanner alone fails.
- **Dated, audited suppression policy** in `scripts/govulncheck-suppress.yaml` covers the only two exceptions, both `github.com/docker/docker v28.5.2+incompatible` (the latest published Go-importable Moby module; upstream `Fixed-in: N/A`): `GO-2026-4887` (Moby AuthZ plugin bypass — lit-ledger does NOT install or use any Docker AuthZ plugin; the `cmd/supervisor` sidecar only invokes the Docker SDK on operator-controlled container/image/network/volume APIs) and `GO-2026-4883` (off-by-one in Moby plugin privilege validation — lit-ledger does not install Docker plugins and the supervisor never invokes plugin-install / grant-privilege APIs). Every entry carries `accepted_at`, `review_by`, and `tracking_url`; the wrapper parses dates as `datetime.date` (typos like `not-a-date` fail closed), verifies the entry's `module` matches the actual finding's call-graph trace frames, WARNS on any past-due `review_by`, and HARD-FAILS when `review_by` is more than `GOVULNCHECK_STALE_FAIL_DAYS` (default 90) days in the past so suppressions cannot rot forever. Tunable via env var for emergencies.
- **`gosec` is now enforced via `golangci-lint`** at medium+ severity. `.golangci.yml` enables the linter alongside `errcheck`/`govet`/`staticcheck`/`ineffassign`/`unused`, with a documented `excludes` policy: `G104` is suppressed (already covered by the dedicated `errcheck` linter, with its curated read-side exclude list), and the test-only rules `G301`/`G302`/`G304`/`G306`/`G404` are scoped out via a `_test\.go` exclusion (test fixtures legitimately use 0o644/0o755 under `t.TempDir()` and deterministic `rand.NewSource(<const>)` seeds for property tests). All production-code findings were addressed in-place: G118 (request-scoped ctx in goroutine) annotated at the two long-running fire-and-forget call sites in `MegaBackupService.RunBackup`/`CalibreSyncService.StartSync` (both intentionally rebuild ctx via `WithActivity(context.Background(), …)` so the work survives request return); G204 (subprocess) annotated at the five `calibredb` exec sites in `internal/calibre/writer.go` (binary path is project-controlled via `SetBinaryPath`, args are validated against the allowlist or by `validateFileExists`/positive-int checks, and `exec.CommandContext` does not invoke a shell); G304 (file inclusion) annotated at every project file open whose path is upstream-validated by `resolveSafeLibraryFile` / `calibre.SafeRelativeLibraryPath` / `canonicalizePath` + `matchRoot` / `validateFilename` / `Engine.backupDir`; G404 annotated at `Reconciler.NewReconciler`'s backoff-jitter source (math/rand is correct for non-crypto jitter; deterministic via `WithReconcilerJitterSource` in tests); G703 (path traversal taint) annotated at the four operator-config validators in `internal/config/config.go::Load` whose `os.Stat` / `os.MkdirAll` calls ARE the validator for `DATA_DIR`/`DB_PATH`; G301 annotated at the supervisor socket-dir 0o770 mkdir (group-traversable parent intentional — appuser is a `RUNTIME_GID` supplementary member); G306 annotated at `cmd/generate-settings-registry/main.go` 0o644 write (generated source mirror is checked into the repo and world-readable). Every `//#nosec` annotation carries a `--` separator and a WHY phrase per CLAUDE.md rule 9; `gosec -tags fts5 -severity medium ./...` and `golangci-lint run ./...` both report 0 findings post-change.

### Changed

- `metadata.Provider.SearchByTitle` interface now returns `[]Candidate` (ranked top-K) instead of `*BookMetadata`; the caller-visible `metadata.SourceResult.Metadata` field is preserved as a back-compat mirror of `Candidates[0].Metadata`. The `Candidate.Reason` field is constrained to a closed enum (`metadata.Reason*` constants) mirrored against `querynorm.Label*`; `metadata.ReasonValues` lists the legal set and a contract test asserts every literal `Reason:` assignment in source belongs to it. The variant cascade now skips `no-author` when the title is already clean (no decoration / subtitle stripped), so `Variants("Foundation", "Isaac Asimov")` returns a single `original` variant — emitting `no-author` for an already-clean title would re-issue the same query without the author and dilute recall. The variant-dedup key is length-prefixed (`"<len>|<lower-title>|<lower-author>"`) instead of the previous NUL-separated scheme so embedded NUL bytes cannot collide two distinct (title, author) pairs into one key.
- Library: absorbs full-text search — `/search?q=...` now redirects to `/library?q=...`; `SearchPage` removed. When `?q=` is present Library switches into search mode (FilterPanel hidden, grid-only layout, results via the `search()` API helper against `GET /api/search`); when absent, the existing filter UX is unchanged. The top-bar search in `Layout` navigates to `/library?q=...` directly; a "Back to Library" button exits search mode and preserves any non-`q` filter params in the URL.
- Dashboard:
  - Every stat card, recent-loan row, and reading-status count badge is now a link.
  - Recently Added and Recent Loans render in a symmetric 2-column layout.
  - Empty media-type categories are hidden once the counts query resolves; skeletons still render for the full canonical set while loading so the strip does not shift.
  - Extracted `<StatCard>` and `<LinkedListRow>` primitives under `web/src/components/` for reuse.
- Navigation:
  - `BookDetail` Loan History card gains a "View all loans" header link; a per-book active loans list is pending a backend endpoint (`GET /api/books/:id/loans`) — documented inline as a WHY comment on the placeholder section.
  - `ContactDetail` Loan History card gains the same "View all loans" header link.
  - `CalibreLibraryDetail` Back button converted from an `onClick`-based `<Button>` into a real `<Link to="/calibre/libraries">` (preserving right-click / middle-click / shift-click semantics the `navigate()` call would have lost).
- Calibre book history is now an in-page dialog opened from `BookDetail` rather than a standalone route. The old `/calibre/books/:bookId/history` URL now redirects to `/books/:bookId?history=open` so existing bookmarks still land on the history view (now rendered in a modal over the book detail page). The new `CalibreBookHistoryDialog` component (`web/src/components/CalibreBookHistoryDialog.tsx`) carries the timeline / versions / tombstone rendering that previously lived in `pages/CalibreBookHistory.tsx`. `CalibreLibraries` header gains Link-style navigation to `/calibre/overlap` ("Overlap analysis") and `/settings#backups` ("Global backup config").
- Settings: unified the backup management surface. The Backups section on `/settings` now covers both manual database backups (`/api/backups/*`) and full-directory Calibre library backups (`/api/backup/calibre/*`) as two stacked cards under a single `<section id="backups">` anchor so deep links to `/settings#backups` scroll to the combined surface. The two lifecycles keep distinct cards because their API shapes (`BackupRecord` vs `MegaBackupRecord`) and their operations (simple create/verify/delete vs schedule/restore/history) are genuinely different — a forced single table would have misrepresented either axis. `/backup/calibre` now redirects to `/settings#backups` (any query string is dropped; the retired page had no query-param surface) and the standalone `CalibreLibraryBackup.tsx` page is gone. The Calibre Integration card in Settings gains a "Manage Calibre libraries" link to `/calibre/libraries` to make the Settings = global-config / `/calibre/libraries` = per-library-operations split explicit.

- Sidebar consolidates Calibre + Backup into a single "Calibre" entry. Backup management now lives under `/settings#backups`; the Backup tab inside each Calibre library's detail page deep-links there. Legacy `/mega-backup` and `/backup/calibre` bookmarks both redirect in a single hop (to `/calibre/libraries` and `/settings#backups` respectively).
- ESLint in `web/` now treats `<div onClick>` without a proper `role` as a warning via `jsx-a11y/no-noninteractive-element-interactions` (paired with `jsx-a11y/click-events-have-key-events` for keyboard parity). Scoped to `src/**/*.tsx`; pre-existing overlay / stop-propagation containers carry targeted `eslint-disable-next-line` comments anchored to the new `ui-cursor-affordance` skill.
- Bumped `eslint-plugin-react-hooks` to `7.1.1` (stable) in `web/package.json`; despite the Dependabot branch name referencing the canary build `7.1.0-canary-52684925-20251110`, the final pinned version is the stable release.

- `POST /api/books` and `PUT /api/books/:id` now strictly reject unknown `source` values with HTTP 400 instead of silently coercing them to `manual`; empty string still defaults to `manual`.
- Setup Wizard Calibre step "already registered" (409) branch now locates the existing library and triggers an initial sync instead of silently skipping it.
- Upgraded release automation to generate multi-platform binaries and multi-arch Docker images.
- Setup Wizard data-directory step now allows configuring a persistent override (previously read-only).
- Setup Wizard Calibre step is reorganized around an explicit opt-in toggle; skipping the step no longer leaves stale `calibre_enabled` state in the database.
- `PUT /api/config/:key` now validates and atomically handles `data_directory_override` (an empty value deletes the row) and `calibre_enabled` (boolean string).
- The legacy `/mega-backup` frontend route (and any nested deep links) now redirects directly to `/calibre/libraries` via a `<Navigate replace />` shim so existing bookmarks keep working after the rename and sidebar consolidation.
- The pre-push hook now runs `make lint-source-coverage` whenever the media-source registry, migration, tracked UI surfaces, or ingestion call sites change, so registry drift cannot land without accompanying UI and test updates.

### Added

- Persistent bulk metadata enrichment subsystem with auto-apply. New `POST /api/enrichment/jobs` enqueues a single in-process job that resolves an `EnrichmentFilter` (`bookIds` / `mediaType` / `source` / `authorContains` / `titleContains` / `missing[]`) to a stable book-id list at submit time and walks each book through the existing per-book enrichment service with bounded concurrency (4-worker semaphore + per-book `defer recover()`). After each successful per-book fetch the worker calls `EnrichmentService.ApplyMergedToBook`, which writes the merged metadata (first non-empty per field, "blank wins" — curated values are preserved) onto the books row using the same field-merge rules the EnrichmentPanel UI applies on the per-book path. Cover routing flows through the package-shared `services.RouteCoverFields` helper (extracted from `internal/api/books.go`'s `routeCoverFieldsForUpdate`) so a URL-shaped cover lands on `coverImageUrl` and a path-shaped cover on `coverImagePath` regardless of which entry point produced the write. Without auto-apply the user's library would stay visually unchanged after a "successful" bulk run — they would have to open every book and click Apply manually; the trade-off vs the per-book picker (bulk uses merged defaults, per-book lets users pick a source per field) is documented in `.llm/skills/enrichment-jobs.md`. The full surface — `POST /api/enrichment/jobs`, `POST /api/enrichment/jobs/preview`, `GET /api/enrichment/jobs/active`, `GET /api/enrichment/jobs`, `GET /api/enrichment/jobs/:id`, `POST /api/enrichment/jobs/:id/cancel` — is rate-limited (1 hit / 10 s) on the mutating endpoints and returns 409 Conflict with the existing job id when an active job already exists. State is persisted in the new `enrichment_jobs` + `enrichment_job_books` tables (migration `023_enrichment_jobs.sql`) plus a partial UNIQUE index that closes the cross-pool race (migration `024_enrichment_jobs_unique_active.sql`), so the job survives process restarts; `EnrichmentJobService.Start` calls `RepairOrphans` at boot to rewrite any `running` rows left by a crash to `failed` with `last_error = 'interrupted by process restart'`. The Library page grows a single primary "Enrich Library" button (disabled with a tooltip showing live progress when a job is active), per-row multi-select in BOTH grid and list views with a contextual "Enrich selected" action bar, an `EnrichmentFilterDialog` showing a live "Will enrich N books" preview count, and a 5 s books-list refetch poll that activates only while a bulk job is running so users see the merged metadata land without navigating away. New `EnrichmentJobs` page (`/enrichment/jobs`) renders the active job's progress bar + per-book outcomes via the new `<JobProgress>` primitive. The single-active-job invariant is locked in by the AST contract test `internal/services/enrichment_job_single_active_contract_test.go` (asserts `Enqueue`'s first repo call is `GetActiveJob`); auto-apply is locked in by `internal/services/enrichment_apply_test.go` (per-field merge rules, cover routing, "blank wins" preservation) and `TestEnrichmentJobService_BulkAutoApply` (end-to-end: bulk run mutates the books row); end-to-end coverage lives in `internal/db/enrichment_jobs_test.go`, `internal/services/enrichment_job_service_test.go`, `internal/api/enrichment_jobs_test.go`, plus the Vitest suites `web/src/components/__tests__/JobProgress.test.tsx`, `EnrichmentFilterDialog.test.tsx`, and `web/src/pages/__tests__/Library.bulk-enrich.test.tsx` (covers the new list-view checkbox + active-job poll). Codified by the new [enrichment-jobs](.llm/skills/enrichment-jobs.md) skill.
- Settings search across all configurable values (Settings page + setup wizard) using fuzzy match-sorter. The sticky search input on `/settings` and the wizard review step indexes label, description, key, group, and current value of every entry in `settings.All()`; typing "ollama" or "calibre" or even a free-form value collapses the page to the matching fields. An empty-result state surfaces "No settings match `<query>`. [Reset filter]" per [.llm/skills/ui-empty-error-states.md](.llm/skills/ui-empty-error-states.md). The single-source-of-truth registry is the auto-generated `web/src/lib/settings-registry.ts`, joined at runtime with `/api/config` values; codified by the new [settings-registry](.llm/skills/settings-registry.md) skill.
- "Reset all to defaults" with confirmation dialog and per-field reset, including secret-aware behavior. New `POST /api/config/reset` (body `{"keys": [...]?, "includeSecrets": false}`) and `POST /api/config/:key/reset` honor `Resetable=false` and `Sensitivity` flags atomically via `repo.SetMany`. The `<ResetConfirmDialog>` enumerates every key that will revert ("3 settings will revert: Calibre Mode, Ollama URL, Theme"), defaults focus on Cancel, and gates credential wipe behind an opt-in "Also wipe credentials (API keys, tokens, secrets)" checkbox so a routine reset never deletes a user's API keys, OAuth tokens, or other `Sensitivity >= SensRedactInList` values (the gate covers credentials AND secrets, not just `SensSecret`). Per-field reset surfaces inline on every modified field via `<SettingField>`. Rate-limited to 1/10s per IP at the handler.
- Auto-host third-party dependencies via the new `lit-ledger-supervisor` sidecar (Calibre + Ollama). The supervisor is a separate binary at `cmd/supervisor/main.go` that owns Docker daemon access; the lit-ledger main image stays socket-free and talks to the supervisor over a unix socket via a narrow allowlisted RPC (`internal/supervisor/proto/proto.go` — Action + DepID, that's it). New `dep.calibre.{enabled,mode,binary_path}` and `dep.ollama.{enabled,mode,url,model,embed_model}` settings drive the per-dep mode toggle in Settings and the wizard's Calibre/LLM steps; ModeAuto delegates lifecycle to the supervisor, ModeExternal expects the operator to manage the dependency out-of-band. The `<DependencyModeToggle>` runs a supervisor pre-flight before letting the wizard advance. Codified by the new [dependency-autohost](.llm/skills/dependency-autohost.md) and [supervisor-rpc-contract](.llm/skills/supervisor-rpc-contract.md) skills; locked in by AST contract tests (`internal/deps/contract_test.go`, `internal/supervisor/rpc_contract_test.go`) and shell lints (`scripts/lint-no-docker-socket-in-main.sh`, `scripts/lint-deps-yaml-services.sh`).
- Title-search query-resilience layer: every `metadata.Provider.SearchByTitle` (Google Books, Open Library, Library of Congress) now runs a small ordered cascade — `original`, `stripped-decoration`, `stripped-subtitle`, `no-author` — and returns up to `MaxCandidates` (5) ranked `Candidate{Metadata, Confidence, Reason}` sorted by confidence descending. The cascade fixes the canonical "no results found for any Narnia book" regression where decorated trailing parentheticals (`The Horse and His Boy (The Chronicles of Narnia, No. 5)`) caused upstream `intitle:"…"` operators to miss; stripping the decoration on the second variant matches. Implementation lives in the new `internal/metadata/querynorm/` package (pure functions, no I/O); `metadata.SourceResult` widens with `Candidates []Candidate` (top-1 mirrored into `Metadata` for back-compat). Cap at 5 keeps the candidate-picker payload small while leaving room to disambiguate. The cascade short-circuits at the first variant that returns ≥1 hit — later variants would dilute the candidate pool with weaker matches. Codified by the new [source-query-resilience](.llm/skills/source-query-resilience.md) skill; pinned by an AST contract test (`internal/metadata/title_search_uses_querynorm_contract_test.go`) that fails CI if any future `SearchByTitle` implementation forgets to call `querynorm.Variants` (the delegation-wrapper exemption is a structural whitelist — final return must call `inner.SearchByTitle` AND the body must not reference `net/http` request-construction surface, so a hand-rolled `client.Do(req)` cannot bypass the rule; the contract walks aliased imports via `testutil.ImportLocalNames`, so `nethttp "net/http"` and `. "net/http"` shapes are caught with the same fidelity as the canonical `http` selector — for `. "net/http"` this means bare Ident-form `Get`/`Post`/`Head`/`PostForm`/`NewRequest`/`NewRequestWithContext` calls are matched without the package qualifier); per-keyword positive tests + paired negative-case fence in `querynorm_test.go` ensure deleting any decoration keyword fails CI; httptest-driven cascade tests for all three providers (`{googlebooks,openlibrary,loc}_variant_test.go`) prove clean=1-call, decorated≥2-call, full-miss-lists-every-variant, and first-hit-stops-cascade; weight invariants (`TestScoreCandidate_WeightsSumToOne`, `TestScoreCandidate_MaxAchievable`) reference the new exported `Weight*` constants by name; the in-memory `Cache` grows a `kind` discriminator + deep-copy on Set/Get so cross-type retrieval returns `ok=false` and a caller mutating its returned slice cannot poison the cache; OpenLibrary gains a `WithLimiter` constructor option so the rate-limit contract is testable without sleeping for real seconds.
- `EnrichmentPanel` Candidate Picker (Phase 1 — frontend half of the title-search recall fix). When `SourceResult.Candidates` is non-empty, `web/src/components/EnrichmentPanel.tsx` renders a picker as a _prelude_ to the per-field grid: expanded when any source's top confidence < 0.85 OR sources disagree on ISBN-13 / normalized title-author key, collapsed with an "Other matches (N)" expand button otherwise. Each candidate card carries the cover thumbnail (via existing `<CoverPreview>`), title, authors, year, a confidence `<Badge>` with `aria-label="Match confidence: 87%"`, and the deduped set of source(s) that returned it. Selecting a non-default candidate re-derives the per-field grid below — the chosen candidate's `BookMetadata` becomes the basis for "source: X" rows so the existing per-field selector stays intact. Default selection = top-1 confidence across all sources. Deduplication keys on ISBN-13 first, then normalized title-author. Codified into the existing [metadata-enrichment-ux](.llm/skills/metadata-enrichment-ux.md) skill (Phase 2 marker removed); locked in by `web/src/components/__tests__/EnrichmentPanel.candidate-picker.test.tsx` covering (i) all-agree-collapsed, (ii) disagree-expanded, (iii) switch-re-derives-grid, (iv) confidence-badge-aria-label.
- New `GET /api/system/status` endpoint reporting per-subsystem availability (loans, contacts, calibre, ebook sync). Returns HTTP 200 with structured `{available, reason?}` per subsystem so the dashboard can render skeleton/empty/disabled states without probing each list endpoint individually. Service errors are reported as `"temporarily unavailable"` (distinct from the empty-rows `"no ... configured"` reason) so a transient backend failure does not masquerade as a fresh-install state. Wired through `RegisterRoutes` so the route shares the same single SyncService construction as every other sync-handling route. ([api/system_status.go](internal/api/system_status.go))
- Shared dashboard primitives `<EmptyState>` and `<DataErrorState>` (`web/src/components/`) replace the previous ad-hoc `text-destructive` "Failed to load" patterns. `<DataErrorState>` is intentionally non-blocking: it announces via `role="status"` (polite) rather than `role="alert"` (interruptive) so transient fetch errors don't interrupt screen-reader users; reserve `role="alert"` for blocking errors (form save failure, destructive op rejected). Documented in the new [ui-empty-error-states](.llm/skills/ui-empty-error-states.md) skill.
- `<StatCard>` evolution: explicit zero-count policy via `hideWhenZero` / `showWhenZero` discriminated-union props. Summary strip now hides Authors/Loans/Contacts cards at zero (Books retains `showWhenZero` as the headline KPI); the source strip filters and collapses entirely when no source has books. Enforced by new ESLint rules `lit-ledger/no-raw-data-error-text` and `lit-ledger/stat-card-zero-policy`. Backed by Vitest contract tests `web/src/__tests__/dashboard-fresh-install.test.tsx` and `web/src/__tests__/no-failed-to-load-text.test.tsx` that mount the Dashboard under all-empty / all-error / mixed states and assert zero noise + zero literal "Failed to load" text in any rendered DOM tree.
- Two-stage onboarding gate via new `/onboard` route + `LibrarySeedWizard` page (`web/src/pages/LibrarySeedWizard.tsx`). `OnboardGate` (`web/src/App.tsx`) composes inside `WizardGate`: once `wizard_completed === "true"`, it requires EITHER `library_seeded === "true"` OR `books.meta.total > 0` before rendering the dashboard, otherwise redirects to `/onboard`. The `LibrarySeedWizard` offers three entry points (Add a book, Connect Calibre, Import) plus an explicit Skip that writes `library_seeded=true`. `library_seeded` is a new persisted config key (server-side; never `localStorage`). Pass-precedence rules ensure a slow/hung `GET /api/books` cannot freeze the dashboard for users who already opted past onboarding. Locked in by `web/src/__tests__/OnboardGate.test.tsx` (no-flash on bookmark, no-flash on skip, redirect symmetry).
- UI clickability enforcement layer:
  - ESLint rules: `stat-card-must-link`, `detail-page-requires-backlink`, and `dashboard-density-cap` (with shared `DASHBOARD_DENSITY_CAPS` constant exported from `web/eslint-rules/dashboard-density-caps.js` so the rule and the Vitest contract consume the same numbers).
  - Vitest contract tests: `stat-card-link-contract`, `route-reachability`, `dashboard-density`, and `dashboard-states-navigable`.
  - Playwright specs: `dashboard-clickability`, `book-to-contact-one-click`, `detail-page-backlink`, and `a11y-regression` (latter adds `@axe-core/playwright` devDep).
  - Shell belt-guard: `scripts/lint-stat-card-link.sh` + self-test wired into `make lint-frontend`, `make test-scripts`, and `scripts/preflight-agent-contracts.sh` diff triggers.
  - `StatCard.tsx` marks its `as="static"` branch with `data-stat-card-static="true"` so runtime contracts, the ESLint rule, and the belt-guard all recognise one shared opt-out name.
  - `Card` primitive (`web/src/components/ui/card.tsx`) marks its outer `<div>` with `data-card-root="true"` so the Vitest density contract counts the same set of Cards as the AST-level ESLint rule.
  - `jsx-a11y/no-static-element-interactions`, `jsx-a11y/interactive-supports-focus`, and `jsx-a11y/anchor-is-valid` upgraded from unset/warn to error in `web/eslint.config.js`; three existing call sites carry narrowly-scoped disable comments documenting why (drag-drop dropzones where the real interactive element is the nested `<input type="file">`; the tablist container which uses roving tabindex on its children; a stopPropagation-only wrapper inside a row).
  - `CalibreBookHistory.tsx` and `CalibreLibraryDetail.tsx` Back buttons converted to real `<Link>`s so the detail-page back-link invariant holds (and right-click / middle-click / shift-click semantics the `navigate()` call would have lost are preserved).
  - Codified by a new "Clickability Contract" section in `.llm/skills/ui-ux-patterns.md` with cross-links from `ui-button-primitives.md` and `web-accessibility.md`.
- Lightweight Edition hierarchy + work-key cross-source dedupe (PR-4 Workstream 4c). The same book arriving from Calibre (digital ebook) and LibraryThing (physical copy) now collapses to a single `books` row with two Editions and `media_type='both'`. Migration 021 widens the existing `editions` table with `source_id`, `external_id`, `created_at` columns plus a partial UNIQUE index on `(book_id, source_id, COALESCE(format,''))`, and adds `books.work_key` (nullable, indexed). The dedupe key is a normalized ISBN-13 when available (ISBN-10 lifted via the 978 prefix), else an NFKD-decomposed + punctuation-stripped + whitespace-collapsed `title|author` pair (`internal/services/workkey.go`). On ingest hit, existing non-empty scalar fields WIN and only blanks fill in (`services.MergeBlankFields`), preserving user enrichment. The authoritative classifier once editions exist is `services.DeriveMediaTypeFromEditions`. `BookDetail` renders an "Available as" strip listing each edition with its source badge, format, and per-edition `physical`/`digital` label. Calibre re-syncs on an unchanged library produce zero writes (idempotent on the partial UNIQUE index). Guarded by `internal/services/dedupe_test.go`, `internal/services/workkey_test.go`, `internal/services/mediatype_test.go::TestDeriveMediaTypeFromEditions`, `internal/db/editions_test.go`, and `internal/db/migrate_test.go::TestMigration021AddsEditionsColumns`.
- Media type (`digital` | `physical` | `both` | `unknown`) axis on every book, derived on ingest from the observed format set (digital formats: epub, pdf, mobi, azw3, cbz, cbr, djvu, txt, rtf) and the connector's default (LibraryThing → physical; Calibre → digital). Surfaced as a Library filter checkbox group (`?mediaType=...`), a `<MediaTypeBadge>` on `BookCard` and `BookDetail`, and a "By media type" StatCard strip on the Dashboard (`/api/books/media-type-counts`). Connectors may opt into the new optional `connector.MediaTyped` interface (`DefaultMediaType() string`) to declare their predictable type; mixed-media connectors fall through to per-book derivation via `services.DeriveMediaType`. Guarded by `TestDeriveMediaType`, migration 020 backfill tests, `TestConnectorContract_MediaTypeOrDerived`, a new `media-type-coverage.test.tsx` invariant test, and the `scripts/lint-media-type-coverage.sh` shell lint (`make lint-media-type-coverage`). Codified by the new [media-type-coverage](.llm/skills/media-type-coverage.md) skill.
- Metadata Enrichment per-field source selector with a current-vs-proposed diff preview (PR-2): one row per applicable field with a `<select>` of "Keep current" / "Merged" / each populating source, "Unchanged" / "Will change" badges, a preferred-source hint when the remembered source skipped a field, and `localStorage`-remembered preference (`PREFERRED_SOURCE_STORAGE_KEY`). Codified by the new [metadata-enrichment-ux](.llm/skills/metadata-enrichment-ux.md) skill.
- SafeHtml component: source-supplied book descriptions and enrichment prose render through DOMPurify with a strict allowlist and an anchor-hardening hook (`target=_blank`, `rel=noopener noreferrer`); empty/strip-to-empty input renders a muted fallback instead of literal tags.
- CoverPreview component: per-source thumbnails in the Metadata Enrichment panel with lazy-load, new-tab anchor for absolute URLs only, and a diagnostic placeholder that surfaces the failing URL on load error.
- Library-grid and detail-page covers: `BookCover` always routes through `/api/books/{id}/cover` (SSRF/scheme-validated backend endpoint) and falls back to a `role="img"` placeholder on error.
- `hasCover` field on `GET /api/books` list entries and `GET /api/books/{id}` detail responses, derived in-memory from `coverImagePath`/`coverImageUrl` (whitespace-trimmed, no filesystem access).
- `FileUploadButton` primitive (`web/src/components/ui/FileUploadButton.tsx`) — a `<label>` styled via `buttonVariants()` so file-upload controls match the Button visual contract.
- LibraryThing source connector now supports live credential Test and incremental Sync. Settings accept an `apiKey` (password-typed) and `username`; Test probes `librarything.ck.getauthor` against `lewis,c_s` to validate the developer key, and Sync fetches the per-user RSS feed at `https://www.librarything.com/rss/books/<username>` and dispatches every item through the same dedupe / persist path as TSV import. The one-shot TSV upload path remains the authoritative full-library backfill. The connector declares `CapOneShotImport | CapTestConnection | CapContinuousSync | CapMultipleAccounts`. A new HTTP client package (`internal/sources/librarything/api`) owns REST + RSS calls with a 10s default timeout, `User-Agent: lit-ledger/<version> (+https://github.com/wallstop/lit-ledger)`, typed `ErrRateLimited` / `ErrUnauthorized` errors, and strict no-credential-in-logs semantics. Server config accepts `LIBRARYTHING_REST_BASE` / `LIBRARYTHING_RSS_BASE` overrides so integration tests can redirect traffic at an `httptest.Server`.

- Book cover image serving via `GET /api/books/{id}/cover`: redirects (302) to `book.coverImageUrl` when it carries an `http`/`https` scheme, or streams the local cover file under the active Calibre library root when `book.coverImagePath` is populated. Rejects path-traversal (`..`, absolute paths, drive letters, symlink-escapes) and non-HTTP URL schemes. `Cache-Control: private, max-age=3600`. The `/books/:id` page now renders the real cover with `onError` fallback to the colored placeholder.
- Book formats / "Editions & Copies" end-to-end: new `book_formats` table (migration 019) owned by the Calibre sync service, exposed via `GET /api/books/{id}/formats`, surfaced on the `/books/:id` page with size and a download button, and served via `GET /api/books/{id}/formats/{format}/download` (same traversal + symlink-escape guards as the cover endpoint). The book-detail DTO carries `formats` (omitted when empty).
- Calibre schema-drift test built from an upstream-referenced canonical schema (`internal/calibre/schema_reference.go` + `internal/calibre/schema_drift_test.go`), so reader queries cannot reference columns that do not exist in real Calibre libraries. This is the guardrail that would have caught the `b.isbn` regression.
- `.llm/skills/source-connector-contract.md`, `.llm/skills/recommendation-provider-contract.md`, and `.llm/skills/ui-cursor-affordance.md` codify the patterns introduced across the surface so future contributors (human or AI) cannot regress them.
- Recommendations now dispatch through a Provider registry; the existing LLM pipeline is the first provider. The page exposes an engine selector (defaults to 'All'). Future providers (TasteDive, Goodreads, OpenLibrary) can register without UI changes.
- `GET /api/recommendations/providers` returns the registered engines with availability and capabilities. Existing recommendation endpoints accept an optional `?engine=<id>` query parameter (defaults to `all`). `GET /api/recommendations` now filters the persisted history list by `?engine=<id>` so the Recommendations page's engine tabs narrow the recent list to a single provider; omitting the parameter (or passing `all`) returns cross-engine results.
- Generic `SourceConnector` abstraction under `internal/sources/connector`: every external data source (Calibre, LibraryThing, future Goodreads / OpenLibrary / TasteDive) now implements a small `Connector` interface with a self-describing JSON-Schema settings blob, capability flags (`one_shot_import`, `continuous_sync`, `test_connection`, `multiple_accounts`), and a process-scoped `Registry` guarded by `internal/sources.Registry` so a connector cannot advertise an unknown source id.
- Concrete connectors: `internal/sources/calibre` adapts the existing `calibre_libraries` table (preserving the rich per-library UX) and `internal/sources/librarything` wraps the existing TSV import path; future sources drop in without bespoke API or UI work.
- Migration 017 (`source_configs`, `source_config_schedules`) introduces a generic table pair for non-Calibre connector instances with `UNIQUE(source_id, label)` and cascade-on-delete for schedules. Calibre is intentionally NOT migrated into this table — its connector adapts the pre-existing `calibre_libraries` rows so operators keep the UX they already rely on.
- `GET /api/source-connectors`, `GET/POST /api/source-configs`, `GET/PUT/DELETE /api/source-configs/:id`, `POST /api/source-configs/:id/{test,sync,import}`, and `PUT/DELETE /api/source-configs/:id/schedule` wire the connector surface over HTTP. Capability mismatches return HTTP 400 with a ValidationError; `import` accepts a `multipart/form-data` upload under `file`.
- `SourceSchedulerService` (`internal/services/source_scheduler_service.go`) fires scheduled `connector.Sync` calls for `source_config_schedules` rows. Runs in-process alongside the Calibre scheduler, reuses the same panic-recovery / singleton-mode / reload pattern, and writes back `last_run` / `next_run` after every tick.
- Frontend `/settings/sources` page (`web/src/pages/settings/Sources.tsx`): unified list of configured sources with Test / Sync / Import / Delete affordances gated by connector capabilities, plus a schema-driven "New config" dialog. Calibre rows deep-link to the existing `/calibre/libraries` page to preserve its rich per-library UI.
- `web/src/pages/settings/SourceConfigForm.tsx` renders a minimal JSON-Schema form (`string`, `password`, `number`, `integer`, `boolean`) without dragging in a full JSON-Schema form library.
- "Sources" sidebar entry added to `web/src/components/Layout.tsx`.
- `POST /api/admin/reattribute-source` endpoint for re-running source reattribution with a custom date range; flips `source='manual'` books whose `created_at` lies in the supplied window to the requested target source. Gated behind `ENABLE_UNSAFE_ADMIN_ENDPOINTS` and the existing admin-token + loopback guard. Unlike migration 016, this endpoint flips every `source='manual'` book in the window regardless of `import_history`; use carefully.
- Calibre multi-library support: lit-ledger can now register and operate against an arbitrary number of Calibre libraries in parallel, with cross-library overlap, per-book history, and per-file version identity surfaced through the API and web UI.
- SHA-256 content hashing during Calibre sync: every `digital_files` row ingested via Calibre now carries a canonical 64-char lowercase-hex `file_hash`, enabling exact version identity and duplicate detection across libraries.
- Per-sync presence snapshots and tombstone diffing: each Calibre sync writes an append-only row per observed book to `calibre_book_presence`; books that disappear are recorded in `calibre_book_tombstones` and re-appearance monotonically extends the tombstone's last-seen window.
- Cross-library overlap, per-book presence history, and version detection service (`internal/services/overlap_service.go`) backed by the `calibre_book_overlap` view and completed-sync-only semantics (crashed or failed syncs never shadow the previous successful snapshot).
- Calibre cross-library overlap and per-book history REST endpoints: `GET /api/calibre/overlap` returns every book present in two or more libraries (as `ListResponse[CalibreOverlapRow]`), `GET /api/calibre/books/{bookId}/presence` returns the merged presence/tombstone timeline for one book, and `GET /api/calibre/books/{bookId}/versions` returns the distinct SHA-256 versions observed for a book as `ListResponse[BookVersion]`.
- Per-library Calibre schedule CRUD endpoints: `GET /api/calibre/libraries/{libraryId}/schedules`, `POST /api/calibre/libraries/{libraryId}/schedules` (201 on success, 409 on duplicate `(library_id, kind)` conflict), `PUT /api/calibre/libraries/{libraryId}/schedules/{kind}` (200 on success, 404 if the schedule does not exist), and `DELETE /api/calibre/libraries/{libraryId}/schedules/{id}` (204 on success, 404 if the schedule does not belong to the library). Mutations reload the in-process gocron runner so sync/backup cadence changes take effect without a process restart.
- In-process gocron v2 scheduler (`internal/services/scheduler_service.go`): per-library, per-kind sync and backup jobs driven by either cron expressions or interval seconds, with a clock-skew clamp on `last_run_at`, per-job panic recovery so one crash cannot take down the process, and automatic reload when a schedule row changes.
- Frontend Calibre management pages: `/calibre/libraries` (list and add/edit libraries), `/calibre/libraries/:id` (per-library detail, schedules, and sync history), `/calibre/overlap` (cross-library overlap explorer), and `/calibre/books/:bookId/history` (per-book presence and version timeline).
- Multi-library setup wizard flow: the Calibre step now supports adding multiple libraries in one pass, each with its own sync interval and optional backup cron; skipping the step still cleanly clears `calibre_enabled`.
- Calibre nav entries (sidebar "Calibre" group and "Calibre Backup") are gated on the `calibre_enabled` config flag and hidden when Calibre integration is disabled.
- Architecture Decision Record [`docs/adr/0001-calibre-identity-model.md`](docs/adr/0001-calibre-identity-model.md) documenting the layered identity model (SHA-256 + ISBN + fuzzy title/author), presence/tombstone history model, and per-resource DB-backed scheduling model.
- `.llm/skills/calibre-multi-library.md` contributor skill codifying the invariants, APIs, and testing patterns for the multi-library Calibre surface so future agents cannot regress the identity/history model.
- First-class `source` field on every book row (calibre, librarything, csv, json, manual, ebook_sync), persisted via migration 012 with a NOT NULL `CHECK` constraint matching the registry in `internal/sources`.
- `GET /api/sources` returns the registered media-source registry (id, display name, icon, route slug, surfaced flag) for UI drivers.
- `GET /api/books/source-counts` returns per-source book counts including zero-count entries for every registered source, an aggregate `totalBooks` field, and an `other` bucket capturing any rows whose source is not in the registry (drift canary).
- `GET /api/books?source=<id>` accepts a multi-valued (and comma-separated) `source` query parameter; unknown or malformed values return HTTP 400.
- Setup Wizard now triggers an initial Calibre sync after library creation (including the 409 already-registered branch) so users see their ebooks immediately without hunting for the Settings sync button.
- Server-side filesystem browser API: `GET /api/fs/roots`, `GET /api/fs/browse`, `GET /api/fs/stat`, and `POST /api/fs/mkdir`, with allowlist-based path validation and symlink-escape redaction so clients cannot enumerate paths outside approved roots.
- `FS_BROWSE_ROOTS` environment variable (colon-separated on Linux/macOS, semicolon-separated on Windows) to expose additional filesystem roots to the in-app file picker beyond the platform defaults.
- `DirectoryBrowser` and `PathInputWithBrowser` UI components; every path field in the Setup Wizard, Settings, Ebook Sync, and Mega Library Backup pages now uses the in-app file picker instead of raw text entry.
- Explicit "Enable Calibre integration" toggle in the setup wizard and settings page; disabling the toggle hides the Calibre library section entirely and no library paths are required when off.
- Data directory override: users can now persist a new data directory via the setup wizard or settings; the override takes effect on the next process restart, and a restart-required banner is surfaced in the UI when a pending override is detected.
- `data_directory_override` and `calibre_enabled` persisted config keys in the `app_config` table.
- Frontend test infrastructure: Vitest, React Testing Library, MSW, and Playwright, with 155 frontend tests covering pages, filesystem components, wizard, and settings flows and coverage ratchet floors enforced in CI.
- `ui-path-inputs` contributor skill and `make lint-path-inputs` guardrail; ESLint rule + pre-push + CI step enforce that every filesystem path input uses `PathInputWithBrowser`.
- Renamed the "Mega Library Backup" surface to **Calibre Library Backup** and moved it under `/settings#backups`. The canonical API prefix `/api/backup/calibre/*` stays; the legacy `/api/mega-backup/*` endpoints continue to work for one release and now emit `Deprecation: true` and a `Link: </api/backup/calibre>; rel="successor-version"` header. The `/backup/calibre` URL is preserved for one release as a thin redirect to `/settings#backups`.
- Book source discovery surfaces in the web UI: every `BookCard` and the book detail page now render a `<SourceBadge>` driven by `GET /api/sources`; the Library filter panel gains a multi-select "Source" group (plumbed into the URL as repeated `?source=` params); the Dashboard grows a "By source" stat strip linking to pre-filtered Library views and backed by `GET /api/books/source-counts`. The Library table/list view now carries a "Source" column and the Dashboard "Recently Added", "Currently Reading", and "Want to Read" lists render an inline `<SourceBadge>` so source provenance is visible on every book-rendering surface.
- `media-source-coverage` contributor skill plus a new five-layer guardrail (`internal/sources` Go tests, `web/src/__tests__/source-coverage.test.tsx` Vitest suite, `web/e2e/source-discoverability.spec.ts` Playwright spec, `scripts/lint-source-coverage.sh` shell lint with self-tests, and the `lit-ledger/require-source-badge` ESLint rule) that collectively block drift between `internal/sources/registry.go` and the Library filter, Dashboard "By source" strip, `BookCard`/`BookDetail` badges, and book-ingestion stamping sites.

### Removed

- Standalone `web/src/pages/CalibreLibraryBackup.tsx` page. Its functionality now lives inside `/settings#backups`; `/backup/calibre` remains as a thin redirect to `/settings#backups` for one release so legacy bookmarks keep resolving. `CalibreLibraryBackup.tsx` is no longer in the `detail-page-requires-backlink` ESLint allowlist or the `detail-page-backlink` Playwright spec parametrization.

### Security

- Filesystem browser is strictly allowlisted; requests for paths outside `$HOME`, the active data directory, `FS_BROWSE_ROOTS` entries, and platform-standard roots (`/mnt` and `/media` on Linux; `/Volumes` on macOS) are rejected with HTTP 403 and logged at warn level.
- Symlink targets that resolve outside the allowlist are reported as entries but never followed; their target paths are redacted from the API response to prevent information disclosure.
- Rate limiter (10 rps / burst 20) protects all `/api/fs/*` endpoints against enumeration abuse.

### Migrations

- `013_file_hash_index.sql`: enforce SHA-256 identity on `digital_files.file_hash`. Pre-flight coerces any legacy non-canonical hash to `NULL`, then adds a partial `UNIQUE` index (`file_hash IS NOT NULL`) and paired `BEFORE INSERT` / `BEFORE UPDATE` triggers that `RAISE(ABORT, ...)` on any non-64-lowercase-hex write.
- `014_calibre_presence.sql`: add STRICT tables `calibre_book_presence` (append-only per-sync snapshots, enforced by a `BEFORE UPDATE` trigger that permits only the `ON DELETE SET NULL` cascade on `book_id`) and `calibre_book_tombstones` (one row per `(library_id, calibre_book_id)` with monotonic `first_seen_at` enforced by trigger), plus the `calibre_book_overlap` view that reads each library's most recent completed sync only.
- `015_calibre_schedules.sql`: add STRICT table `calibre_schedules` (per-library, per-kind sync/backup schedules) with an XOR `cron` ^ `interval_seconds` CHECK, 60s interval floor, `UNIQUE(library_id, kind)`, a `next_run_at` monotonic trigger, a clock-skew CHECK `last_run_at >= created_at`, and a partial enabled-only index for the scheduler's hot-path poll.

## [v0.1.0] - 2026-04-10

### Added

- Initial public release.

<!-- markdownlint-enable MD024 -->
