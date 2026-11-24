# Session 215 — Browser-bound regular OIDC sign-in

The GitHub connector confirmed [the invitation PR](https://github.com/Ambiguous-Interactive/lit-ledger/pull/201)
and [the CodeRabbit guidance PR](https://github.com/Ambiguous-Interactive/lit-ledger/pull/202)
had merged. Main at `196e447` passed [CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45305812611/job/138151242710).
The sole open PR was the [TypeScript and React dependency update](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203).
Web already used React 19.3.1. The PR would also change the mobile React pin
and replace the TypeScript 6 compiler used for root and web tooling. Its
frontend dependency guard, test typecheck, and mobile export check failed.
The required [CI Success check failed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

[Issue #200](https://github.com/Ambiguous-Interactive/lit-ledger/issues/200)
was the next reader-access issue. The focused API test originally failed
because a successful web start set zero cookies. After the change, two
pending attempts get separate cookies. Only the matching cookie allows the
state to be consumed, and a completed state cannot be used twice. Repository
tests cover legacy rows issued without a verifier. Native and invitation
flows retain their existing handoff formats.

```bash
go test -tags fts5 ./cmd/server ./internal/{api,services,db} -run 'OIDC' -count=1
```

Chromium 159.0.8154.6 and a loopback identity provider exchanged signed tokens
through `/sso/return?tenant=family`. Two isolated browser contexts started
regular sign-in for the same previously linked reader and finished in reverse
order. Both reached the original book page, and each callback cleared only
its own cookie. The provider checked the configured redirect URI and PKCE for
both exchanges.

The same Chromium scenario passed through an HTTPS reverse proxy. The browser
accepted a Secure `__Host-` cookie for each attempt and removed it after the
callback. Loopback HTTP used the callback-scoped development cookie.

CodeRabbit found that the API expired the cookie when the state store failed
before consuming the attempt. A SQLite fault in the focused API test reproduced
the deletion. The API now returns 503 while preserving the cookie, and the
pending attempt can complete after the store recovers. Two concurrent callbacks
for that attempt produce one session and one provider exchange.

The callback page originally offered only a fresh sign-in after that failure.
Its new retry test keeps the requested route through 503 and 429 responses.
In Chromium over HTTPS, a real SQLite failure displayed **Retry sign-in**.
After recovery, the retry completed the same attempt and returned to the
requested book.

[ADR 0006](../docs/adr/0006-browser-bound-oidc-login.md) records the browser
binding, callback alias, and rolling-upgrade behavior.
