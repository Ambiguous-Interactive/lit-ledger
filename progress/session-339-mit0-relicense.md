# Session 339 · Relicense to MIT-0 with contributor policies (O3)

Focus item O3 ([#365](https://github.com/Ambiguous-Interactive/lit-ledger/issues/365)).
Lit Ledger is now MIT No Attribution, copyright Ambiguous Interactive.
The root and all four workspace `package.json` files declare `MIT-0`.
`CONTRIBUTING.md`, `SECURITY.md` and `CODE_OF_CONDUCT.md` are new. The
O1 `License Check` gate now also checks the project's own license.

## Baseline and result

A new real-tree test in `scripts/check-licenses.test.mjs` compares
`LICENSE` and every `package.json` with `policy.project` in
`scripts/license-policy.json`. At `e018a22` it failed with six errors:

```text
LICENSE must be the MIT-0 text, titled "MIT No Attribution", with the copyright line "Copyright (c) <year> Ambiguous Interactive"
package.json declares "MIT"; set "license": "MIT-0"
packages/api-client/package.json declares no license; set "license": "MIT-0"
packages/domain/package.json declares no license; set "license": "MIT-0"
apps/mobile/package.json declares no license; set "license": "MIT-0"
web/package.json declares no license; set "license": "MIT-0"
```

After the change all 23 tests pass, and the full gate passes with the
O1 package counts unchanged:

| Artifact                               | Packages | Excepted | Violations |
| -------------------------------------- | -------: | -------: | ---------: |
| Go: `./cmd/server`, `./cmd/supervisor` |       66 |        0 |          0 |
| npm: `web`                             |       77 |        0 |          0 |
| npm: `@lit-ledger/mobile`              |      521 |        1 |          0 |
| npm: `@lit-ledger/api-client`          |        0 |        0 |          0 |
| npm: `@lit-ledger/domain`              |        0 |        0 |          0 |

Perturbing the collected inventory (`--write-inventory`, then
`--inventory`) makes the gate exit 1 with one project license error each
time:

| Change                                    | Error                                        |
| ----------------------------------------- | -------------------------------------------- |
| `LICENSE` back to MIT, Eli Pinkerton      | `LICENSE must be the MIT-0 text ...`         |
| MIT-0 text with the old holder            | `LICENSE must be the MIT-0 text ...`         |
| `license` removed from `web/package.json` | `web/package.json declares no license ...`   |
| Root `package.json` back to `MIT`         | `package.json declares "MIT"; set ... MIT-0` |

GitHub's license API reads the branch as MIT-0:
`gh api "repos/Ambiguous-Interactive/lit-ledger/license?ref=o3-mit0-relicense"`
returned `{"license":"MIT-0","name":"MIT No Attribution","path":"LICENSE"}`,
while `main` still returned `MIT`.

## go-licenses cannot classify MIT-0

With the MIT-0 `LICENSE`, the gate first failed with 37 violations: every
package of the main module, reported as `NOASSERTION`. go-licenses v2.0.1
uses `github.com/google/licenseclassifier/v2` v2.0.0, which has an `MIT`
template but none for `MIT-0`. It is still missing upstream, and
[google/licenseclassifier#75](https://github.com/google/licenseclassifier/issues/75)
is open. When no candidate file is classified, go-licenses reports each
package as its own library with the license `Unknown`
(`licenses/library.go`, `Libraries`).

The gate now treats an `Unknown` package as first-party only when
`go list -deps` reports it in the main module (`.Module.Main`) for one of
the six targets. Before, those packages were grouped under the root
`LICENSE` and skipped, so the coverage is the same:

- Code under the module with its own recognized license file is still
  reported under that license and checked.
- Any other module is still checked. That includes `<module>-extras` and
  a separate module whose path extends the main module's, such as
  `<module>/tools`.

A first version matched on the `<module>/` import-path prefix. The
automated review on PR #403 showed that a prefix match would also skip a
nested dependency module. The unit test now has that case, and it fails
under the prefix rule.

The root `LICENSE` was never checked before; the project check now
verifies its text.

pkg.go.dev lists `MIT-0` as redistributable
(`golang/pkgsite` `internal/licenses/licenses.go`), so the public module's
docs are unaffected.

## Sources

- `LICENSE` and the canonical text in `PROJECT_LICENSE_TEXTS` come from
  `gh api licenses/mit-0`. The embedded text is byte-equal to that body.
- `CODE_OF_CONDUCT.md` is the Contributor Covenant 2.1 from
  `EthicalSource/contributor_covenant` (`release`, `e0324b3`). Only the
  contact placeholder changed, and Prettier changed the bullet markers.
- The DCO 1.1 text in `CONTRIBUTING.md` is verbatim from
  <https://developercertificate.org/>.

## Decisions

- **Reporting contact.** Conduct and security reports go to the
  repository's private vulnerability reporting form. The org's public
  email names a person, so it is not published here. The form needs a
  public repository with private reporting enabled.
  `GET /repos/Ambiguous-Interactive/lit-ledger/private-vulnerability-reporting`
  returns 404 while the repo is private. The same request on the public
  `signal-fish-server` returns `{"enabled":false}`. Until the cutover, only
  org members can read these files. Step 2 of O7
  ([#376](https://github.com/Ambiguous-Interactive/lit-ledger/issues/376))
  now enables the form on the new public repo before the export is pushed,
  so the files are never public without a working channel. The automated
  review on PR #403 raised the gap.
- **DCO enforcement.** `CONTRIBUTING.md` asks for `git commit -s`.
  Nothing checks it yet. The check is deferred to
  [#402](https://github.com/Ambiguous-Interactive/lit-ledger/issues/402).
