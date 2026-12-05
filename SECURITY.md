# Security policy

## Report a vulnerability

Report a suspected vulnerability privately through GitHub's
[Report a vulnerability](https://github.com/Ambiguous-Interactive/lit-ledger/security/advisories/new)
form. Only you and the maintainers can read the report. Do not open a public
issue, pull request or discussion about it.

Include what you can of the following:

- the affected component: server, web UI, mobile app, supervisor or
  Compose files
- the version, commit or container image digest
- the steps to reproduce, and what an attacker gains
- any proof of concept, logs or suggested fix

The maintainers confirm the report, agree on its severity with you and
develop the fix in a private fork of the advisory. The advisory is published
with the release that fixes it. You are credited unless you ask not to be.

## Supported versions

Lit Ledger is in its 0.x series. Security fixes land on `main` and ship in
the next release. Only the latest release receives fixes, so upgrade before
you report a problem in an older one.

## Scope

In scope:

- the Go server and its HTTP API, OPDS and progress-sync endpoints
- the web UI and the official iOS and Android apps
- the supervisor, release images and Compose files in this repository
- the managed deployment at `library.litledger.io`, which runs the same
  release image

Out of scope:

- a vulnerability in a dependency that Lit Ledger cannot reach; report it
  to that project
- Calibre and other programs that Lit Ledger starts as separate containers;
  report those to their maintainers
- denial of service by sheer request volume, and findings that need a
  compromised device or administrator account
