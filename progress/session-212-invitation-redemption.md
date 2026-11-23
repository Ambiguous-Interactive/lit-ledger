# Session 212 — Invitation redemption

GitHub main matched the local base at `ae828a9`.
[`CI Success` passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45268231643/job/138023664164)
and there were no open pull requests. This work addresses access loss in the
[first-time invitee workflow](https://github.com/Ambiguous-Interactive/lit-ledger/issues/186).

Redeem a reader invitation while the separate membership reader is unavailable.
Check that redemption committed, that the recipient received the scoped role and
session, and that the bearer authenticates once membership reads recover.

```bash
go test ./internal/services -run '^TestIdentityServiceRedeemInvitation/returns_the_committed_role' -count=1
```

Before the change the test confirmed the invitation was consumed, then failed
with `sql: database is closed` because response construction read membership
after committing. After the change it received the committed reader grant and
successfully authenticated with the returned session. The repository contract
checks the grant returned for both library and instance-admin redemption, and
the API test checks that redemption and `/api/auth/me` report the same role.
Both independent rechecks found no remaining issues. The backend coverage gate
passed, with 80.2% statement coverage in the repository redemption method and
83.3% in the service method.

[Issue #197](https://github.com/Ambiguous-Interactive/lit-ledger/issues/197)
tracks the equivalent access risk when session rotation succeeds before
principal lookup. The OIDC handoff remains part of issue #186.
