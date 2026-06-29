# Session 148: Contacts card details

## Scope

- Continue the contacts design-system queue with the metadata block inside each
  Contacts card.
- Preserve existing card titles, optional email/phone/notes content, optional
  row omission, detail links, and filtering behavior.

## Changes

- Added focused coverage requiring each contact card's details to render through
  a semantic `dl` with a stable `contact-card-details-*` hook and contact-scoped
  accessible name.
- Added focused coverage proving email, phone, and notes labels/values render
  for populated contacts and absent optional rows stay omitted.
- Updated `Contacts.tsx` so card email, phone, and notes rows use the shared
  `KVList`/`KV` primitive instead of raw icon/text blocks.
- Updated `PLAN.md` and `CHANGELOG.md` for the user-visible Contacts card
  detail refinement.

## Red-Green Notes

- Red: `Contacts.body.test.tsx` failed because cards had no semantic
  `contact-card-details-*` description list.
- Green: after migrating the card metadata to `KVList`/`KV`, the focused body
  suite passed and the full Contacts page suite continued to pass together.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Contacts.body.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `cd web && npx eslint src/pages/Contacts.tsx src/pages/__tests__/Contacts.body.test.tsx --max-warnings=0`
- `cd web && npx vitest run src/pages/__tests__/Contacts.body.test.tsx src/pages/__tests__/Contacts.dialog.test.tsx src/pages/__tests__/Contacts.pagination.test.tsx src/pages/__tests__/Contacts.shell.test.tsx src/pages/__tests__/Contacts.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run check:plan-checkboxes`
- `npm run preflight:changelog`
- `git diff --check`

## Review

- Adversarial review found three issues: name-only contacts produced an empty
  semantic details list, long unbroken phone values could overflow narrow cards,
  and the Contacts create-success test still used a flaky typed name input.
- Fixed by rendering `KVList` only when a contact has at least one optional
  detail row, truncating phone values with a title fallback, adding no-detail
  and long-phone coverage, and switching the create-success name field setup to
  a direct change event.
- Third-pass adversarial review reported no functional issues after verifying
  the no-empty-list guard, long-phone truncation/title fallback, deterministic
  create-success name setup, `KVList`/`KV` semantics, optional row omission,
  stable hooks, filtering, and detail-link preservation. The only finding was
  this stale progress wording, now corrected.
