# Contributing to Lit Ledger

Thank you for helping. This guide covers the terms for contributions and
how a change lands.

## License and sign-off

Lit Ledger is licensed under [MIT-0](./LICENSE), copyright Ambiguous
Interactive. Your contribution is licensed to everyone under the same
terms. There is no contributor license agreement.

Instead, sign off every commit to certify the
[Developer Certificate of Origin 1.1](#developer-certificate-of-origin-11).
Sign off with `git commit -s`. Git then adds a trailer with the name and
email from your Git configuration:

```text
Signed-off-by: Your Name <you@example.com>
```

To add a sign-off to the commits already on your branch, run
`git rebase --signoff origin/main`, then force-push the branch. The
`DCO Sign-Off` CI job enforces this: a pull request carrying a commit
without a matching `Signed-off-by` trailer fails `CI Success` (commits
authored by GitHub bots are exempt, since a bot cannot sign).

## Before you start

- Report a security vulnerability privately, as [SECURITY.md](./SECURITY.md)
  explains. Never put one in a public issue or pull request.
- For a bug or a small fix, open a pull request.
- For a new feature, a protocol change or a new dependency, open an issue
  first so the approach can be agreed.
- Everyone who takes part follows the
  [Code of Conduct](./CODE_OF_CONDUCT.md).

## Making a change

1. Set up the toolchain with the
   [devcontainer](./README.md#development-container-with-vscodium-on-macos),
   or install the versions in
   [Focused development checks](./README.md#focused-development-checks).
2. Keep a pull request to one change, and add a test for every behavior it
   changes.
3. Run the checks for the files you changed. The
   [mandatory gates](./.llm/skills/mandatory-gates/SKILL.md) list them. `make test`
   and `make lint` cover the backend, frontend and scripts. Format changed
   files with `npx prettier --write -- <files>`.
4. Record user-visible changes under `## [Unreleased]` in
   [CHANGELOG.md](./CHANGELOG.md).
5. For a visual change, show before and after captures in the pull request
   description.

AI agents follow the same rules, starting from
[.llm/context.md](./.llm/context.md).

## Dependencies

Code compiled or bundled into a shipped artifact may use only the licenses
that [scripts/license-policy.json](./scripts/license-policy.json) allows.
GPL-family code is not linked into Lit Ledger. Run `make check-licenses`
after you add or update a dependency. The `License Check` CI job runs the
same gate.

## Review and merge

A pull request merges when the required `CI Success` check is green and
review feedback is resolved. Maintainers squash-merge, so the pull request
title becomes the commit subject on `main`.

## Developer Certificate of Origin 1.1

```text
Developer Certificate of Origin
Version 1.1

Copyright (C) 2004, 2006 The Linux Foundation and its contributors.

Everyone is permitted to copy and distribute verbatim copies of this
license document, but changing it is not allowed.


Developer's Certificate of Origin 1.1

By making a contribution to this project, I certify that:

(a) The contribution was created in whole or in part by me and I
    have the right to submit it under the open source license
    indicated in the file; or

(b) The contribution is based upon previous work that, to the best
    of my knowledge, is covered under an appropriate open source
    license and I have the right under that license to submit that
    work with modifications, whether created in whole or in part
    by me, under the same open source license (unless I am
    permitted to submit under a different license), as indicated
    in the file; or

(c) The contribution was provided directly to me by some other
    person who certified (a), (b) or (c) and I have not modified
    it.

(d) I understand and agree that this project and the contribution
    are public and that a record of the contribution (including all
    personal information I submit with it, including my sign-off) is
    maintained indefinitely and may be redistributed consistent with
    this project or the open source license(s) involved.
```

Source: <https://developercertificate.org/>
