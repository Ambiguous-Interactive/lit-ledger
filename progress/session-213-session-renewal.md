# Session 213 — Session renewal

GitHub main matched the local base at `52c77ad`.
The main push passed [CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45275627133/job/138049321820),
and there were no open pull requests. [Issue #197](https://github.com/Ambiguous-Interactive/lit-ledger/issues/197)
took priority because a failed refresh could strand an invite-only reader.

```bash
go test -tags fts5 ./internal/services -run 'TestIdentityService(RefreshSessionPreservesBearerOnPrincipalReadFailure|OIDCLoginDoesNotIssueSessionOnPrincipalReadFailure)$' -count=1
```

With membership reads unavailable, the original bearer failed authentication
after a refresh error, and OIDC login persisted a session it never returned.
After moving principal reads ahead of both writes, the original bearer
authenticated after the outage, refresh succeeded on retry, and audit history
recorded one successful rotation. The successor carried the reader role and
lost library access when that membership was revoked. Failed OIDC login left
no new session or success audit event.

The session transactions still own rotation and login audit writes. Successful
responses use the session fields returned by the write, and subsequent bearer
authentication loads current roles. OIDC invitation binding remains tracked
by [issue #186](https://github.com/Ambiguous-Interactive/lit-ledger/issues/186).

Both independent rechecks found no remaining issues. The focused service,
API, and repository checks covered refresh lifetime limits, bearer reuse,
and concurrent rotation.
