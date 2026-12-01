# Session 281 · Restore live updates in signed-in web sessions

Work started from main at `2949254e1760c0c71a76946f0560a440f32fabbe`
in a separate worktree. Main's CI Success passed, no draft PR was open,
and the two dependency proposals still had failing CI Success checks.
The web manifest already used the native TypeScript 7 compiler alias and
kept TypeScript 6 for tooling. The web dependency proposal changed a
manifest without its lockfile, and the root proposal also changed the
mobile React versions. Both proposals await passing checks.
[Main CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46543528700/job/142291291710)
[Root proposal](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
[Web proposal](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)

## Verification

Open a contact with an active loan in Chromium against the embedded
Go app and a disposable SQLite library. Return the loan from an
independent signed-in browser. On main, `GET /api/events` responded
401 and the observer still showed **Active** until reload. With the
bearer stream, it showed **Returned** in place. Book Detail also
updated in place after renewal.

The browser regression holds delivery of a successful refresh response.
The independent browser returns another loan while the old streams are
closing. Both tabs that share the renewed credential reconnect with the
successor and display the missed return, then receive another return
live. Revocation rejects a reconnect and both tabs return to sign-in.
Signing out the independent browser aborts its stream.

The Go regression initially delivered a loan frame after the session
was revoked. The revised test verifies that session and library-role
revocation close the stream before another frame, and that a reader's
invalidation contains root query keys without another user's job details.
The frontend tests also verify a fresh read when a first stream opens
during an older pending snapshot, and cover Activity's scoped refetch
for job, dependency, and schedule events.

```bash
npm run build --workspace web
go build -tags fts5 -o /tmp/lit-ledger-realtime ./cmd/server
WEEKLY_BROWSER_REVIEW=1 WEEKLY_SERVER_BINARY=/tmp/lit-ledger-realtime \
  npm run test:e2e --workspace web -- weekly-persistence.spec.ts -g "loan updates"
go test -tags fts5 ./internal/api ./internal/services \
  -run 'RegisteredEvents|EventsHandler|AuthenticateBearerToken|RefreshSession'
```

Authenticated JSON reads also coordinate with renewal so automatic refetches
can catch up without sending a retired bearer. Initial account validation,
writes, and browser origins without Web Locks are covered by the follow-up.
[Live updates issue](https://github.com/Ambiguous-Interactive/lit-ledger/issues/299)
[Shared-tab renewal follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/302)
