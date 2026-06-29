# Session 130: Library responsive mobile layout

## Scope

- Complete the remaining Library responsive mobile layout audit.
- Focus on controls and shell containment that could still force narrow
  viewports to scroll horizontally after the grid/list body work.
- Preserve existing search, filters, grid/list switching, pagination, bulk
  selection, and enrichment behavior.

## Changes

- Added responsive-control coverage for the Library search form, search input
  wrapper, view toolbar, search-mode toolbar state, pagination summary, and
  pagination controls.
- Made the Library search form mobile-first with a stacked base layout,
  `sm:flex-row` promotion, and min-width-safe input wrapper.
- Added persistent search semantics with a named search region, `type="search"`,
  and an explicit searchbox label.
- Removed the search-mode empty view-toggle placeholder from the toolbar.
- Made the view/pagination toolbar stack on narrow screens and return to an
  inline justified layout at `sm`.
- Added pressed-state semantics to the grid/list view-toggle buttons.
- Added wrapping to pagination controls so multi-page controls cannot force a
  narrow viewport wider.
- Added `min-w-0` containment to the app shell content column and main element
  so wide child content, including Library list tables, scrolls within its own
  wrapper instead of expanding the whole page.
- Added a Playwright responsive audit for Library catalog, list, and search
  modes across mobile, tablet, and desktop viewport widths.

## Red-Green Notes

- Red: the new responsive-controls test failed because the Library search form
  and view toolbar had no stable hooks and still used fixed inline layouts.
- Green: after adding mobile-first control wrappers, stacked toolbar classes,
  and pagination wrapping, the focused responsive-controls test passed.
- Browser red: the first Playwright audit exposed that the app shell main column
  allowed the list table's `min-w-[52rem]` width to widen the page on mobile and
  tablet instead of staying inside the table overflow wrapper.
- Browser green: after adding `min-w-0` to the shell content column and main
  element, the Playwright audit passed at mobile, tablet, and desktop widths.
- Review green: after adversarial review, the search form gained explicit
  search semantics, the view buttons gained pressed state, and the e2e test
  replaced its forced click with explicit instant scrolling, hit-test
  assertions, and a real mouse click.

## Verification

- `cd web && npx vitest run src/pages/__tests__/Library.responsive-controls.test.tsx --pool=forks --maxWorkers=1 --reporter=verbose`
- `npm run typecheck:test --workspace web`
- `npm run typecheck:e2e --workspace web`
- `cd web && npx eslint src/components/Layout.tsx src/pages/Library.tsx src/pages/__tests__/Library.responsive-controls.test.tsx e2e/library-responsive.spec.ts --max-warnings=0`
- `npm run build --workspace web`
- `cd web && npx playwright test e2e/library-responsive.spec.ts --project=chromium`

## Review

- The browser audit acted as the adversarial layout review for this slice: it
  caught the shell containment problem that jsdom class-contract tests could not
  see.
- A focused adversarial review found missing persistent search semantics,
  missing view-toggle pressed state, and a brittle forced Playwright click.
- The first two findings were fixed in the Library UI and unit coverage; the
  e2e audit now scrolls the real button into view, verifies the center point
  hit-tests to the button, and performs a real mouse click without `force`.
- Follow-up review reported no findings. Its residual unit-test gap was closed
  by querying the view toggle as a named group and asserting pressed-state
  changes after switching to list view.
