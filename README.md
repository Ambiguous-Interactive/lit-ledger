# lit-ledger

## About this repository

Lit Ledger is published as open source under the MIT-0 license
(see [LICENSE](LICENSE)). This repository starts from a fresh single
commit: the development history before the open-source cutover stays
private ([ADR 0011](docs/adr/0011-open-source-cloud-split.md)). The API
contract lives in [docs/openapi.yaml](docs/openapi.yaml).

Library Management Software!

## Features

- **First-class Calibre integration**: register a Calibre library during setup to import ebooks with a `Calibre` source badge. New imports use ISBN or file evidence to group copies, so a short story and a novel can have separate downloads even when the titles and authors match. Repeat syncs refresh moved covers and downloads, apply source-only title corrections, and preserve local edits. Field ownership covers titles, authors, rating, description, language, publisher, series, series position, and tags: a field Calibre changed after import follows the source unless Lit Ledger edited it too, in which case the sync log and the Calibre library page list the per-field conflict until the two sides agree. Calibre rows without UUIDs can still appear in version history after their numeric IDs are reused. File matching across libraries requires evidence that links the bytes to the catalog book. When titles diverge, open the Calibre library to compare them. Make the titles match in Calibre and Lit Ledger, then sync again.
- **Source-discoverable UI**: every book carries a persisted `source` (Calibre, LibraryThing, Manual, Ebook Sync, CSV, JSON). Filter the Library by source, jump from the Dashboard's "By source" stat strip into a pre-filtered view, and see a per-book badge everywhere a title renders.
- **Ebook Sync**: check the import history after a folder or webhook import. The catalog book and its completed history entry are saved together. Resubmit the ebook after an attempt is recorded as failed.
- **Private EPUB staging**: contributors on any server can reserve, transfer, check, and discard an EPUB with the [upload API](./docs/openapi.yaml). Use the same upload ID to resend an interrupted transfer or recover missing or changed staged bytes. The status endpoint shows title and creator suggestions after a background format check or a reason the check failed. Staged files remain private pending malware scanning and edition review, and a published copy lives on the server's configured storage provider — local media on a single host, the S3 bucket on a deployed server.
- **Calibre Library Backup**: integrated into `/settings#backups` alongside manual database backups, with verification, retention, and bandwidth controls. The legacy `/backup/calibre` URL and `mega-backup` API prefix keep working for one release as redirects.
- **Lending**: open **Loans** to see the total active loans. Use **Previous** and **Next** to find a loan, then choose **Mark Returned** on its row. You can also choose **Return** in the contact's loan history, where returned loans stay visible. Returns recorded in another signed-in browser update open contact and book histories. On a phone, both views show the due date, status, and return button without sideways scrolling.
- **Metadata enrichment**: open a book and choose Enrich to review provider matches. Equivalent ISBN-10 and ISBN-13 results share one card with both providers. Use the field picker to choose a provider’s value for each field. ISBN-less matches treat canonically equivalent accent spellings alike when the author and edition details agree. Use Other matches to compare the remaining candidates. When bulk enrichment reports a conflicting edition or an unverified ISBN under Skipped, open the book and review the matches before applying catalog fields. Edition conflicts are listed even when the metadata would leave the book unchanged. A matching ISBN can still require review when the catalog and provider titles differ substantially, even when publication dates are missing or agree. Conflicting issue identifiers marked with a number sign within the same comic series also require review. This includes conflicting issues when one title omits a series year or volume, and the same issue number when both titles identify different runs. For example, `#1` and `#½` identify different issues, and `#½`, `#1/2`, and `#1 / 2` identify the same issue. In Enrichment Jobs, select a recent job to page through its book outcomes. If a book is marked Outcome unknown, inspect its catalog metadata before retrying. Books from a job that ended before it began are marked Not started. The API reports both unrecorded outcomes as `pending`.
- **In-app filesystem picker**: every path input across the wizard, settings, sync, and backup flows uses the allowlisted server-side file browser, so users never hand-type paths.
- **Library invitations**: open Lit Ledger at an address the recipient can reach. For single sign-on, use the origin configured in `OIDC_REDIRECT_URL`. In Memberships, select a library and create an invitation, then share the single-use link from **Copy invitation link**. When single sign-on is configured, invitations created in Memberships require it by default. The recipient opens the link, chooses **Accept with single sign-on**, and completes sign-in in the same browser. Their provider must return the invited email and its verification status with the `email` scope. For token-based invitations, choose **Redeem invitation**. If clipboard access is unavailable, select and copy the link from the field.

After changing a Calibre library path, sync the updated registration to import
from the new path. Any in-flight sync of the old path stops publishing when
the registration changes. If you remove and re-add a Calibre library, create
new sync or backup schedules for it. Their run history starts with their
first scheduled run. If a schedule disappears or is replaced while an edit
is being saved, refresh the list before choosing which schedule to edit.

If a Calibre book has a single valid ISBN, sync its library before choosing
**Enrich**. A verified source can fill a missing catalog ISBN, including on
existing imports. ISBNs already in the catalog are kept.

Start syncs for either or both Calibre libraries in the same Lit Ledger
library. Copies with verified matching files can share one catalog book
and keep both download locations, even when the Calibre libraries store
different formats. Imports use file evidence from completed syncs. An
upgrade preserves older verified matches before the first sync starts.
Conflicting publication years or matches that identify different catalog
books keep the imports separate.

To compare copies that share a catalog book, open **Calibre history** in
Book Detail. Library administrators can see each registered copy's source
ID, UUID, publication date, ISBNs, and available formats. When the
source is missing, its identity changed, or the edition evidence is
ambiguous, the dialog marks the copy for manual review.
When the copies have distinct edition evidence, choose **Preview split**
to see the affected editions and downloads. Confirm to create a separate
book for the selected copy. Reader reviews, reading status, catalog
edits, and published uploads stay on the original book.
If the preview cannot verify the linked downloads, have an instance
administrator sync the Calibre registration and try again.

For a legacy book whose cover moved before Lit Ledger began tracking the source, see [recover a moved Calibre cover](docs/recover-calibre-cover.md).

To transfer your reading history, open **Import / Export** and select
**Download StoryGraph CSV**. Add a reading status to each book you want to
include. The file contains your reviews from libraries you can currently
access, and ratings for books marked read. Review the file and check imported
editions and review settings after uploading it through StoryGraph's
**Import Goodreads** page. Repeating the import can create duplicate entries.
[StoryGraph import instructions](https://thestorygraph.freshdesk.com/support/solutions/articles/79000146300-bulk-import-template) ·
[StoryGraph guidance on duplicate books](https://thestorygraph.freshdesk.com/support/solutions/articles/79000141985-duplicate-books-in-lists)

If session renewal fails because the server cannot load your roles, retry once the service recovers. Your current session remains usable until it expires or is revoked.

On HTTPS and localhost, tabs sharing a Lit Ledger login can open pages,
save changes, and start downloads while the session renews. The requests
wait for the renewed credential. On plain HTTP at a LAN address, a new
request can wait for renewal already in progress in its own tab. Use HTTPS
when several tabs share a login on a network installation. If the browser
loses the renewal response after the server may have rotated the credential,
sign in again. [Browser requirements](https://www.w3.org/TR/web-locks/)

Start and finish web single sign-on in the same browser, with cookies enabled. Open Lit Ledger at the same origin as `OIDC_REDIRECT_URL`, including its scheme, hostname, and port. Use HTTPS in production or loopback HTTP for local development. If you configure a callback alias, use a dedicated frontend path outside `/api`. The built-in server forwards that alias to `/auth/callback`. If you host the frontend separately, redirect the alias to `/auth/callback` on the same origin and preserve the query string. If regular web sign-in fails during a server upgrade, start it again after all instances have been updated.

If the callback reports that single sign-on is temporarily unavailable, choose **Retry sign-in** after the service recovers. The current attempt can still return you to the requested book or page. If the attempt can no longer be verified, choose **Back to sign in** and start a new attempt.

## Setup / First Run

When a tagged release is available, Windows users can download the ZIP for
their processor, AMD64 for x64 or ARM64 for ARM. Compare the output of
`Get-FileHash` for the ZIP with its entry in `checksums.txt`. Extract the ZIP
and run `lit-ledger.exe`, then open `http://localhost:8080`.
[Lit Ledger releases](https://github.com/Ambiguous-Interactive/lit-ledger/releases)

On first launch, the app presents a setup wizard that lets operators:

- Pick the data directory for lit-ledger (via the in-app file picker).
- Optionally enable Calibre integration with an explicit toggle; leaving the toggle off skips all Calibre configuration — no library paths are required. Enabling it triggers an initial sync as soon as the wizard finishes, so Calibre ebooks show up in the Library without any extra clicks.
- Configure ebook sync and backup paths through the same file picker used elsewhere in the UI.
- Choose a color theme and select **Save & Continue**. If the save fails, retry from the theme step or choose a different preset.

The wizard can be revisited later from the Settings page, which mirrors every wizard input.

## Environment Variables

| Variable          | Description                                                                                                                                                                                        |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `FS_BROWSE_ROOTS` | Additional filesystem roots to expose to the in-app file picker. Colon-separated on Linux and macOS, semicolon-separated on Windows. Each entry must be an absolute path to an existing directory. |

`FS_BROWSE_ROOTS` is additive: the file picker always allows the current user's `$HOME`, the configured data directory, and platform-standard mount points (`/mnt` and `/media` on Linux; `/Volumes` on macOS). Requests outside the resulting allowlist are rejected with HTTP 403.

Examples:

```sh
# Linux: expose an external drive and a network mount
export FS_BROWSE_ROOTS="/srv/books:/data/ebooks"

# macOS: expose a secondary internal volume
export FS_BROWSE_ROOTS="/Volumes/Archive:/Users/Shared/Library"
```

Security note: any directory listed in `FS_BROWSE_ROOTS` is reachable through the file-picker UI for any authenticated operator. Only expose directories you are comfortable letting UI users enumerate.

### Backup and recovery

[Recover a library from backups](docs/restore-library.md) using the catalog archive, Calibre snapshots, and the uploaded media store.

### Database

The server stores its catalog in SQLite by default. To run it on Postgres,
set `DB_DIALECT=postgres` and `DATABASE_URL`.

| Variable       | Default              | Description                                                                                                                                                  |
| -------------- | -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `DB_DIALECT`   | `sqlite`             | `sqlite` or `postgres`, in lowercase.                                                                                                                        |
| `DB_PATH`      | `data/lit-ledger.db` | The SQLite database file. Ignored on Postgres.                                                                                                               |
| `DATABASE_URL` | —                    | A Postgres URL or keyword/value connection string. Required with `DB_DIALECT=postgres`, and refused with SQLite. It must not set `options` or `search_path`. |
| `DB_READERS`   | `4`                  | Reader connections in the pool.                                                                                                                              |

The server applies pending migrations at startup. For a deploy, apply them
first with the one-shot `migrate` command. It reads the same variables, then
prints how many migrations it applied. A second run applies none.

```sh
DB_DIALECT=postgres DATABASE_URL='postgres://lit_ledger@db.internal/lit_ledger?sslmode=require' lit-ledger migrate
```

On Postgres, `POST /api/backups` returns 409 because the built-in backup
copies a SQLite file. Use your database provider's backups instead. The
`data_directory_override` setting moves only a SQLite file, so Postgres
ignores it.

### Single sign-on and the official mobile app

Web and mobile sign-in use the same OIDC provider, configured with
`OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, and
`OIDC_REDIRECT_URL`. The official mobile apps complete sign-in through a
custom-scheme callback:

| Variable                    | Default                      | Description                                                                                                                                                                                                                |
| --------------------------- | ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `OIDC_NATIVE_REDIRECT_URLS` | `litledger:///auth/callback` | Comma- or space-separated native callback URLs apps may use to finish sign-in. Unset keeps the official app's callback; an explicit empty value disables native app sign-in. Listing your own values replaces the default. |

Entries must be `https` URLs or private-use custom schemes, without userinfo,
query strings, or fragments. Plain `http` is only accepted for loopback hosts
during local development. Native sign-in stays unavailable until OIDC sign-in
is configured; `GET /api/server-info` reports `nativeRedirect: false` until
then, and the official app reports that the server does not yet allow mobile
sign-in.

Security note: on mobile platforms any installed app can claim a custom
scheme, so a hostile app could receive the authorization response meant for
the official app. The server binds the exchange to the one-use native handoff
verifier only the starting app holds, together with PKCE, so an intercepted
response cannot produce a session; the worst case is a visible failed
sign-in. Add third-party schemes only for apps you trust.

### Media storage

Uploaded library files are stored through a provider chosen at startup.
If the local provider detects cancellation before publication, it discards the
write so a retry can reuse the same key. If a file already exists at that key,
it stays readable until a successful replacement.

| Variable                            | Default            | Description                                                                                                |
| ----------------------------------- | ------------------ | ---------------------------------------------------------------------------------------------------------- |
| `STORAGE_PROVIDER`                  | `local`            | `local` for filesystem storage, `s3` for an S3 bucket. Case-insensitive.                                   |
| `STORAGE_LOCAL_ROOT`                | `<DATA_DIR>/media` | Directory the `local` provider stores objects under; on `s3` deployments, the host-local scratch root for in-flight upload staging. Created owner-only if missing. |
| `STORAGE_CLAMD_SOCKET`              | —                  | Absolute path to a private ClamAV Unix socket for background scans of local EPUBs. Unset records published EPUBs as `unscanned` instead of `clean`. |
| `STORAGE_S3_BUCKET`                 | —                  | Bucket name. Required when `STORAGE_PROVIDER=s3`.                                                          |
| `STORAGE_S3_REGION`                 | —                  | Bucket region. Required when `STORAGE_PROVIDER=s3`.                                                        |
| `STORAGE_S3_PREFIX`                 | —                  | Optional key prefix scoping every object to a bucket sub-path. Surrounding slashes are trimmed.            |
| `STORAGE_S3_ENDPOINT`               | —                  | Service endpoint override, for pointing tests at an S3-compatible server. Leave unset in production.       |
| `STORAGE_S3_KMS_KEY_ID`             | —                  | Selects SSE-KMS. Unset means SSE-S3.                                                                       |
| `STORAGE_PRESIGN_TTL`               | `15m`              | Lifetime of presigned upload/download URLs. Must be positive and at most 7 days (the SigV4 ceiling).       |
| `STORAGE_PRODUCTION`                | `false`            | Marks this process as the managed AWS deployment, where task-local disk is not durable.                    |
| `STORAGE_ALLOW_LOCAL_IN_PRODUCTION` | `false`            | Explicit escape hatch for running a production build on durable local disk outside the managed deployment. |

Durability note: with `STORAGE_PRODUCTION=true` — or with
`DEPLOYMENT_ENV=production`, which arms the same guard — the server refuses to
start on `local` storage unless `STORAGE_ALLOW_LOCAL_IN_PRODUCTION=true`. The
managed AWS runtime is disposable, so local media there would be discarded on
every replacement; failing at boot turns silent data loss into an obvious
misconfiguration. Self-hosted single-node installs on durable disk set both
flags deliberately.

S3 credentials are never read from application config — they come from the AWS
SDK default chain (environment, shared credentials/config files, or an
attached instance role), matching the deployment's least-privilege posture.

### Deployment mode

| Variable         | Default       | Description                                                                                                |
| ---------------- | ------------- | ---------------------------------------------------------------------------------------------------------- |
| `DEPLOYMENT_ENV` | `development` | `development` or `production`. `production` arms the durability guards described below. Anything else is refused. |

`DEPLOYMENT_ENV=production` declares the managed deployment: hosts are
disposable, so every durable byte must live in Postgres and S3. The server
refuses to boot with the mode armed when durable state would silently sit on
host-local disk:

- the database must run on Postgres (`DB_DIALECT=postgres` with
  `DATABASE_URL`): the SQLite file, its backup archives, upload scan state,
  and asset metadata are durable host-local storage;
- media and upload bytes must be configured for `s3` (`STORAGE_PROVIDER=s3`),
  unless `STORAGE_ALLOW_LOCAL_IN_PRODUCTION=true` explicitly acknowledges a
  durable single-node disk. Published copies then live in the bucket;
  in-flight upload staging stays on the host's scratch disk by design — an
  interrupted transfer is retried, never recovered from disk;
- the storage guard also arms itself from the mode, so an explicit
  `STORAGE_PRODUCTION=false` cannot weaken it.

Self-hosted single-node installs on durable disk simply leave
`DEPLOYMENT_ENV` unset (or `development`) and keep every default.

Background jobs coordinate through DB-backed leases, so during a rolling
deploy the old and the new container never run the same enrichment, sync,
backup, or cleanup pass twice. `GET /api/health` is the readiness probe: it
answers 200 only while the database answers a trivial read, and 503 once it
does not, which is what the deploy pipeline's candidate-container health
gate polls.
task role or instance identity.

For EPUB malware scanning, run ClamAV with current signatures and grant Lit
Ledger permission to connect to its private `LocalSocket`. Set
`STORAGE_CLAMD_SOCKET` to that socket's absolute path. Keep archive scanning and
`HeuristicAlerts` enabled, enable `AlertExceedsMax` and
`AlertEncryptedArchive`, and configure `StreamMaxLength` and `MaxFileSize` to
accept the 50 MiB staging maximum. Publish the socket only to trusted
processes. [ClamAV daemon configuration](https://github.com/Cisco-Talos/clamav/blob/main/etc/clamd.conf.sample)

The private upload status shows `scanning`, `clean`, `unscanned`, `failed`, or
`infected`. `unscanned` is the honest verdict of a server running without
`STORAGE_CLAMD_SOCKET`: validated bytes are reviewable and publishable, the
published asset stays marked `unscanned`, and no book is ever recorded as
`clean` without a scanner verdict.
On a local-storage server, open a book and select **Upload EPUB** to stage
a file privately in that book's library. Use HTTPS or localhost so the
browser can calculate the file's SHA-256 checksum. If the transfer stops,
select **Retry upload** to reuse the same reservation. Use **Check status**
to see the result of the format check and malware scan, or **Discard upload**
to release the staged file. With browser storage enabled, reopen
**Upload EPUB** on any book in the same library to recover the upload in
that browser. Select the original file if a retry is needed.

When the scan passes, compare the staged EPUB with the catalog book in
**Review edition**. Choose an existing EPUB edition or select
**Create a distinct EPUB edition**, then select **Save edition choice**.
The choice remains private until you select **Publish EPUB**. After
publication, the download appears under its edition in **Available as**.
If the result is uncertain, use **Check status** before confirming again.
If the server needs replacement bytes, select the original EPUB and
retry the upload with the same upload ID.

Library and instance administrators can select **Remove** beside an uploaded
EPUB in **Available as** and confirm with **Remove EPUB**. The selected copy
disappears from the library immediately. Its bytes are removed by scheduled
cleanup. The edition, other copies, and print loans are preserved.

Open **Reading devices** in the account menu to connect KOReader to your
library's published EPUB catalog. In the KOReader catalog menu, you can search
by title or choose **Sort** → **Recently added** to see new copies first.
Title search keeps the selected order.
Use **KOReader download sync URL** when enabling **Sync catalog** so KOReader
can find newly published copies.
Select **Book cover** for a local EPUB with a supported embedded cover.
After an upgrade, previously published copies gain covers as the server
finishes checking its library files in the background.
Add the **Collections URL** as a separate KOReader catalog to browse curated
collections with the same credentials.
Set `OPDS_PUBLIC_ORIGIN` to support search in readers that require an absolute
template. See the [OPDS setup guide](docs/opds.md).

An unavailable scanner leaves the upload queued for retry. A detection rejects
the upload and the regular private cleanup removes its bytes. Leaving the
socket unset pauses scanning and preserves existing verdicts.

Instance administrators can query `GET /api/audit/events?eventType=upload.scan_failed&libraryId=<id>`
with their bearer session to find staged uploads whose scan failed. The first
failure for each validated transfer is recorded. Scheduled retries of the same
transfer share that audit record. To trace what happened next, match the library
(`libraryId`), upload ID (`targetId`), and uploader. Scan events
(`upload.scan_failed`, `upload.scan_clean`, and `upload.scan_infected`)
identify the uploader in `targetUserId`. The `upload.published` event
identifies the uploader in `actorUserId`.

Edition review remains required. Compare catalog editions with
`GET /api/books/{id}`, then save an existing EPUB edition or choose a distinct
edition for that book through `PUT /api/upload-session-review`. The upload
status returns the saved choice while the EPUB remains private. Send the choice
shown in the status to
`POST /api/upload-session-publication` to publish only that confirmed target.
Existing clients can use `PUT /api/upload-session-publication` to publish
the current saved choice. Library readers can see published
attachments with `GET /api/book-epub-assets?bookId={id}`.
In the web app, open the book and look under **Available as**. Each
published EPUB appears below its edition with a download button.
Download an attachment with `GET /api/book-epub-asset-download?assetId={id}`
and the reader's bearer session. Use `Range` for a partial transfer and
send the response's `ETag` in `If-Range` to resume the same attachment.
The saved filename comes from the catalog title. Browser clients can
send the bearer header with `fetch`. The generated `downloadBookEPUBAsset`
client returns the native `Response` for every HTTP status, including an
unsatisfiable range.

## Configuration

Runtime configuration is persisted in the `app_config` SQLite table and can be edited via the Settings page or the `PUT /api/config/:key` endpoint. Notable keys:

| Key                       | Type                           | Notes                                                                                                                                                                                                                                     |
| ------------------------- | ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `data_directory_override` | string (absolute path)         | If set, the server uses this path instead of the default data directory on startup. **Restart required** after changing. Setting it to an empty value deletes the override.                                                               |
| `calibre_enabled`         | boolean (`"true"` / `"false"`) | Master toggle for Calibre integration. Defaults to `false`. When `false`, the Calibre section is hidden in the UI; existing libraries are preserved (not deleted) so re-enabling restores them. Treat missing or empty values as `false`. |

The `data_directory_override` key is read by the server at startup via a minimal read-only peek at the SQLite config table before opening the primary connection. Changes take effect on the next process restart, and the UI surfaces a restart-required banner when a pending override is detected. To apply a `data_directory_override`, restart the lit-ledger server process (e.g. `systemctl restart lit-ledger`, `docker compose restart`, or re-run the binary). See the Settings page for the full list of persisted config keys.

In **Settings**, open **Customize Colors** to preview a palette. Use a color
picker or enter a three- or six-digit hex value such as `#abc` or `#aabbcc`.
Select **Save Custom Theme** when the palette is ready.
If saving fails, the preview stays in place and you can select **Save Custom Theme** again.

### Bulk enrichment review

In **Enrichment Jobs**, open a completed run and inspect **Skipped** books
for conflicts. For example, a book with a blank publication date and one
recorded author can go to review if a title match adds a coauthor and no
provider verifies the catalog ISBN. Bulk enrichment also leaves the cover
unchanged when plausible title and author matches disagree about it and the
edition cannot be confirmed. Open the book and choose **Enrich from External
Sources** to compare the candidates, select the correct cover, and apply
the fields you want.

### Bulk enrichment startup

Bulk metadata enrichment waits for startup repair before processing jobs.
If the database is temporarily unavailable, the worker logs the failure and
waits 30 seconds between attempts. Queued work resumes after repair succeeds.

## Focused development checks

CI, release builds, and the devcontainer use Node.js 26 with npm 12.2.3.
For a local checkout, install the npm version declared in `package.json`
before running `npm ci`.

To refresh compatible npm dependencies from a clean checkout, run
`npm update --strict-peer-deps`, then `npm run guard:workspace-deps` and
`npm audit`. Review the resulting root lockfile diff. With npm 12.2.3,
the lockfile-only form can reject Tailwind's bundled registry dependency.

To capture the same dependency-install diagnostics as frontend CI, run
`bash scripts/npm-ci-with-diagnostics.sh` from the repository root. It writes
`npm-ci-install.log` and `npm-ci-install-diagnostics.json`.

After a clean workspace install, run
`node scripts/check-expo-sdk-dependencies.mjs` to reproduce the mobile
dependency check from CI. The check contacts Expo's SDK version service.
Exit code 1 reports a dependency mismatch. Exit code 2 reports incomplete
validation, including a network failure or fallback to Expo's bundled map.

To bundle the iOS and Android apps, run this command from the repository root.
Expo writes the Hermes bundles to `apps/mobile/dist`.

```bash
npm exec --workspace @lit-ledger/mobile -- expo export --max-workers 2 --platform all --output-dir dist
```

Put the Go toolchain specified in `go.mod` on your PATH so `go` and `gofmt`
use the same version. Run `make lint-backend` to use the same package
selection and analysis commands as backend CI. To reproduce the Staticcheck
job with its report, run this command from the repository root with
Staticcheck on your PATH.

```bash
bash scripts/run-backend-ci-check.sh staticcheck .cache/staticcheck/staticcheck-report.txt
```

To run the CI service database contracts locally, set
`LIT_LEDGER_TEST_POSTGRES_DSN` to a disposable database named `lit_ledger_test`.
The database role needs permission to create schemas. The command runs the
same service tests against SQLite and PostgreSQL.

```bash
bash scripts/run-postgres-service-contracts.sh
```

To reproduce the Linux CI check for Windows release archives, run
`bash scripts/verify-windows-release-archives.sh dist` from the repository root
after a GoReleaser snapshot build. Keep `checksums.txt` and the archives it
lists together. The check uses GNU `sha256sum`, `unzip`, and Go to verify the
checksums and confirm the architecture of both Windows executables.

On Windows ARM64, run the native startup check from the repository root with
PowerShell 7.4 or newer. Supply the directory containing the snapshot's
Windows ARM64 ZIP. The check starts the extracted server with temporary
SQLite data and waits for its health endpoint. The server uses its default
local storage and does not inherit deployment settings from your shell.

```powershell
./scripts/smoke-release-binary.ps1 -ArchiveDirectory ./dist
```

The web, mobile, and shared workspace build scripts use the native
TypeScript 7 compiler. To run the same compiler from the repository root,
use `npm run tsc -- <arguments>`. Mobile unused-export analysis uses
TypeScript 7's native API and the mobile workspace's TypeScript 6 module
resolver. Web ESLint uses the TypeScript 6 JavaScript API.

Use the [metadata-matching evaluation](docs/metadata-matching-evaluation.md)
to compare the backend scorer with the candidate picker running in Chromium.

For a warm edit loop under one second, start with the smallest test that exercises the behavior you are changing. Keep Vitest open between saves and use `-t` to select a test by name.

```bash
go test -tags fts5 -count=1 -run '^TestNormalizeKey$' ./internal/pathutil
go test -tags fts5 -count=1 ./internal/db/migrate_smoke_test.go
npm run test:watch --workspace web -- src/lib/__tests__/auth-context.test.tsx -t 'boots to unauthenticated when no token is stored'
node --test scripts/check-ci-workflow-guards.test.mjs
```

Confirm that the selected test ran, fails on your new assertion, and then passes with the fix. Run the whole React test file by dropping `-t` and its argument. The SQLite smoke test applies the real embedded migrations to a fresh database. Run the full database suite with `go test -tags fts5 -count=1 ./internal/db`. Cold starts and wider checks can take longer. Use the existing staging preflights and full merge gates for broader verification.

Every PR runs the native Windows ARM64 workspace recovery fixture and PowerShell launcher tests, including PRs that change dependencies. The complete repository install, recovery and Vite smoke run nightly at 08:17 UTC. To request an extra full check, use **Actions → CI Nightly (Race and Windows Recovery) → Run workflow** or run:

```bash
gh workflow run ci-nightly-race.yml --ref main
```

To measure a rollout with authenticated GitHub CLI access, set `ROLLOUT_UTC` to the UTC timestamp of the merge and run the reporter.

```bash
python3 scripts/ci_timings.py --repo Ambiguous-Interactive/lit-ledger --since "${ROLLOUT_UTC:?Set the merge timestamp in UTC}" --full-window --cache-logs --nightly-workflow ci-nightly-race.yml > ci-timings.json
```

The report gives p50 and p95 from workflow creation to the successful required gate for the latest 20 distinct green PRs, including queueing. With `--full-window`, outcome counts, runner-minutes, time to first failure, and nightly results cover completed runs in the entire requested period. Use `--until` to reproduce a fixed cohort. Shorten the date range if GitHub's 1,000-run search limit is reached. The default stops after 20 distinct green PRs and starts the nightly window at the oldest PR run collected. Runner-minutes sum elapsed job time across attempts before billing multipliers. A nightly failure requires inspection to determine whether PR coverage would have caught it.

## Automated reviews

Configure the OpenAI pull request reviewer and inspect weekly browser findings in the [automated reviews guide](docs/automated-reviews.md).

## Development container with VSCodium on macOS

VSCodium uses the Open VSX extension registry and cannot use Microsoft's
official Dev Containers extension. The Open VSX `Codium Devcontainer`
extension is not suitable for this repository because it does not apply
Dockerfile builds, Dev Container Features, Docker volumes, or the full
lifecycle-command set.

Install Docker Desktop, DevPod, and VSCodium. Make sure the `codium` command
is on your `PATH` (VSCodium's Command Palette can install the shell command),
then configure DevPod's Docker provider and install VSCodium's open Remote SSH
extension (`jeanp413.open-remote-ssh`):

```sh
devpod provider add docker
codium --install-extension jeanp413.open-remote-ssh
```

From the repository root, run:

```sh
bash scripts/devcontainer-vscodium.sh
```

The launcher verifies Docker, builds the existing `.devcontainer` with
DevPod's local Docker provider, runs its lifecycle commands, and opens the
workspace in VSCodium over SSH. Rebuild after changing the container
definition with:

```sh
bash scripts/devcontainer-vscodium.sh --recreate
```

The same container definition works with VS Code's Dev Containers extension.
It keeps npm's cache and global prefix under the `vscode` user's home directory,
so both workspace `npm install` and global CLI installs run without `sudo`.
Codex, OpenCode, and Nanocoder are installed from their npm `latest` tags on
create/rebuild and refreshed on each later container start. Restart refreshes
use bounded npm network retries; if the registry is temporarily unavailable,
the container remains usable only when each previously installed CLI and its
package version can still be verified. A missing or broken CLI remains fatal.

Use `DEVPOD_WORKSPACE_ID` when working with more than one checkout. The
launcher defaults to `lit-ledger`.

The Bookworm base image supplies Python 3.11; this is intentional so the
container does not inherit the Python Feature's Microsoft-only Pylance
recommendation, which VSCodium cannot install from Open VSX.

### GitHub MCP in the devcontainer

The devcontainer installs GitHub's native MCP server on amd64 and arm64.
After rebuilding, open Codex in the trusted workspace and run
`codex mcp list`. It should show `github` with status `enabled`.
To confirm repository access, ask Codex to list open pull requests for Lit
Ledger using the GitHub MCP server. Follow GitHub's sign-in prompt when
available, or supply `GITHUB_PERSONAL_ACCESS_TOKEN` in the environment
that launches Codex. Grant the token access to the repository and the
operations you intend to use.

To install the same binary in an existing devcontainer without rebuilding:

```bash
bash .devcontainer/install-github-mcp.sh "$HOME/.local/bin"
```

[GitHub MCP authentication](https://github.com/github/github-mcp-server/blob/v2.3.0/docs/oauth-login.md)

## Docker app data (named volume)

The `docker/docker-compose.yml` stack stores the lit-ledger app's data (the SQLite database) in the `app-data` Docker named volume, mounted at `/app/data`. Docker seeds the fresh volume from the image's `/app/data` directory, which is owned by the non-root `appuser`, so the volume is writable with no host-permission setup. A `docker compose down` _without_ `-v` preserves it across restarts.

If an older Compose deployment bind-mounted the host `./data` directory,
follow the [one-time Docker data migration](docs/runbooks/migrate-docker-app-data.md)
to copy the SQLite catalog and uploaded media into the named volume.

## Contributing and license

Lit Ledger is licensed under [MIT-0](./LICENSE), copyright Ambiguous
Interactive. [CONTRIBUTING.md](./CONTRIBUTING.md) explains how changes land
and the sign-off each commit needs. Report a vulnerability privately as
[SECURITY.md](./SECURITY.md) explains. Everyone who takes part follows the
[Code of Conduct](./CODE_OF_CONDUCT.md).
