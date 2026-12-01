# Session 282 · Shared-tab session renewal

The session started from main at `4081672f2809d06fa0e8bf527f242abd3f3bb740`.
GitHub's connector confirmed that [CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46577040833/job/142404441780)
and that no draft PR was open. The dependency proposals
[#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203) and
[#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) still had
failing CI Success checks. Root and lint tooling still pin TypeScript 6.
The web and mobile builds use the native TypeScript 7 compiler alias.
The web dependency proposal changes its tooling manifest without a matching
lockfile. The root proposal also changes the mobile React versions. Both
remain pending.

## Browser verification

Chromium used the embedded Go app and disposable SQLite libraries. The browser
route held a successful renewal response after the server retired its
predecessor. At baseline, opening another tab sent `GET /api/auth/me` and
received 401. In a second run, **Add Book** sent the write while renewal was
still held instead of queueing it and received 401.

With the fix, the opening tab's validation and an existing tab's StoryGraph
CSV download both returned 200 with the successor. The browser saved
`lit-ledger-storygraph.csv`. Both existing loan histories caught up, accepted
later live returns, and signed out after server revocation.

The account-switch check queued **Add Book**, then redeemed a real invitation
for a different account before releasing the renewal response. The original
tab validated the replacement account. No book write reached the server, the
catalog stayed empty, and the previous account's successor was still accepted
by the server. The browser never sent the retired bearer during that switch.

A separate Chromium run mapped `lit-ledger-lan.test` to the disposable
server and opened it over plain HTTP. The page reported that it was outside
a secure context and had no Web Locks. **Add Book** in the renewing tab
stayed pending until the response was released, then returned 201 with the
successor.

```bash
npm run build --workspace web
go build -tags fts5 -o /tmp/lit-session-302-final ./cmd/server
WEEKLY_BROWSER_REVIEW=1 WEEKLY_SERVER_BINARY=/tmp/lit-session-302-final \
  npm run test:e2e --workspace web -- weekly-persistence.spec.ts \
  -g 'loan updates|queued writes'
go test -tags fts5 ./internal/api ./internal/services \
  -run 'TestAuthRefreshSession|TestIdentityServiceAuthenticateBearerTokenReuseDetection|TestIdentityServiceRefreshMultiGenerationLineage|TestEventsHandler'
```

An authentication lookup interrupted before renewal originally returned an
undifferentiated 500. The focused Go route now returns the documented 503
when the server knows rotation never started. The browser can retry that
case. A generic 500 keeps the predecessor fenced because the commit outcome
can be unknown. The server's tests still reject a retired credential and
revoke the session family on reuse. The web tests also cover a download waiting for renewal, a
write rejected after a login switch, and in-tab coordination where browsers
lack Web Locks. The [architecture record](../docs/adr/0010-authenticated-realtime-events.md)
records the lock ordering, the unresolved renewal marker, and the browser's
secure-context requirement. [Issue #302](https://github.com/Ambiguous-Interactive/lit-ledger/issues/302)

## Hosted review

The expiry callback could still sign out a tab when a replacement login was
already in storage and the browser had yet to deliver its storage event. A
focused test stored a new login, passed the original login's absolute
expiry, and focused the tab. The original callback set the tab to
unauthenticated. With the storage check under the lock, the tab stays
authenticated and adopts the replacement when its event arrives.
[Hosted review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/304#discussion_r4750076453)

```bash
npm run test --workspace web -- src/lib/__tests__/auth-context.test.tsx
```

A subsequent Chromium smoke test used a local HTTPS proxy. A newly opened
tab validated with the renewed credential and **Add Book** waited, then
returned 201 after the response was delivered.
