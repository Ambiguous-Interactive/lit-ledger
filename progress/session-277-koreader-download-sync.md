# Session 277 · KOReader download sync

The GitHub connector confirmed that the local `origin/main` matched main at
`1c986b7b2bc4b30b2ebf0c9c2e811c3e2e5e2cef`, with no open draft PRs and a
successful required check. The delivery branch started there in a separate
worktree to preserve pre-existing devcontainer changes.
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46480283907/job/142069583154)

Both open Dependabot heads had failed CI. Root tooling and web lint use
TypeScript 6.0.3 while the web and mobile builds already use the TypeScript
7.0.2 native alias. The web-only update changes its manifest without
updating the lockfile. Neither proposal was incorporated.
[Root dependency run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108) ·
[Web dependency run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206)

## Reader outcome

KOReader stops an incremental download sync when it reaches the first
acquisition it saved as its marker on the previous sync. The old setup
guide directed readers to the alphabetical catalog. In the official KOReader
v2026.07.1 Linux ARM64 build, both catalog orders initially selected three
existing EPUBs. A fourth EPUB was then published. The alphabetical feed kept
the same first entry and KOReader selected nothing. With `?sort=recent`,
KOReader selected the new EPUB and downloaded it from the scoped catalog.
[KOReader sync implementation](https://github.com/koreader/koreader/blob/v2026.07.1/plugins/opds.koplugin/opdsbrowser.lua)

Reading devices now shows **KOReader download sync URL** after credential
creation. It uses the same origin and credential as **Catalog URL**. The
[OPDS guide](../docs/opds.md#sync-newly-published-epubs-in-koreader) explains
how to configure new and existing sync catalogs, and how to raise KOReader's
per-run limit before a large sync. Using the stock client's queue with that
limit set to one queued one copy from a four-copy catalog. The next regular
sync queued zero copies. Starting with a limit of four queued all four.

## Verification

```bash
npm run test --workspace web -- src/pages/__tests__/ReadingDevices.test.tsx
npm run typecheck:test --workspace web
npm run build --workspace web
npm run test:e2e --workspace web -- reading-devices.spec.ts
go test -race -tags fts5 ./internal/api ./internal/db \
  -run 'Test(OPDS|KOReader)' -count=1
```

The four origin cases initially could not find the sync URL. All seven
Reading devices tests passed with the field in place, including the local
origin, configured HTTPS port, ASCII internationalized host, and IPv6
literal. Chromium confirmed that the new field follows the catalog URL in
the keyboard order and exposes its instructions as an accessible description
at 390 and 1,440 pixels. Both existing browser journeys passed. The OPDS
and KOReader race tests passed.
[Before and after captures](https://github.com/Ambiguous-Interactive/lit-ledger/tree/66a0ef0f955389785b9376606fa905bcdc0a9bd5/pr-visual-evidence/koreader-download-sync)
