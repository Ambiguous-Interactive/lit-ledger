# Session 080 - Library Membership Authorization Slice

Date: 2026-06-01

## PLAN Items Advanced

- Phase 6: `Add membership-aware query filters`
- Phase 6: `Make authorization service-level, not only handler-level`
- Phase 6: `Ensure list endpoints never fetch all rows then filter in memory`

## Completed

- Added principal-aware `BookService` APIs for list, search, detail, counts,
  create, update, delete, and relationship writes.
- Added SQL-level book visibility predicates backed by active
  `library_memberships`, covering book lists, search, source/media counts,
  detail, covers, formats, downloads, and recent-feed rows.
- Added library edit gates for book mutations: instance admins retain global
  access, while library admins and contributors can edit only their libraries;
  readers can browse but cannot mutate.
- Scoped user-content book surfaces to visible books, including ratings,
  reviews, reading-status lists/counts, personal recommendations, and recent
  generated recommendations.
- Scoped Calibre per-book presence/version projections to visible books before
  exposing overlap metadata.
- Scoped loan routes by membership and role: active loans, by-contact loans,
  by-book loans, and detail reads are membership filtered; create/return require
  editable access to the parent book library.
- Updated route classification so recommendation generation now reaches the
  library-role gate instead of being stopped at instance-admin middleware.
- Added focused API and DB coverage for membership leakage, media access,
  mutation roles, user-content visibility, recent recommendations, Calibre
  presence/versions, and loan route behavior.
- Updated `PLAN.md` to mark only this scoped Phase 6 slice complete while
  leaving notifications, admin/operator surfaces, and broader service-level
  hardening open.

## Sub-Agent Review Loop

- Explorer agents identified membership-aware catalog filtering as the highest
  priority Phase 6 follow-up after the library ownership foundation.
- First adversarial review found remaining blockers around book mutations,
  sibling book-backed surfaces, user-content visibility, recommendations, and
  limited tests.
- Main-session implementation addressed those findings across book, user
  content, recommendation, feed, metadata, and loan paths.
- Zeno's adversarial review then found additional blockers in Calibre
  presence/version routes, most loan routes, a recommendation middleware
  mismatch, and stale full-suite test failures.
- Pauli implemented the Calibre per-book visibility gate and tests in a
  separate worker branch of the session.
- Main-session implementation completed the loan route SQL/service/API scoping
  and recommendation middleware correction, then fixed the stale tests.
- Dewey performed a final adversarial review and found no blocking HTTP or
  security bypasses in the scoped slice. Remaining Phase 6 work was explicitly
  kept open in `PLAN.md`.

## Verification

- `go test -tags fts5 ./internal/api -run 'TestBooks(ReadSurfacesAreMembershipScoped|MediaReadSurfacesRequireLibraryMembership)|TestSearch|TestBooksMediaTypeList' -count=1`
- `go test -tags fts5 ./internal/db -run 'TestBookRepositoryContract|TestNoDuplicateMultiLineSQLLiterals|TestSQLiteOnlyQueryAllowList' -count=1`
- `go test -tags fts5 ./internal/services -run 'Test' -count=1`
- `go test -tags fts5 ./internal/api -run 'TestBook(MutationSurfacesRequireEditableMembership|sReadSurfacesAreMembershipScoped|MediaReadSurfacesRequireLibraryMembership)|TestUserContentSurfacesRequireVisibleBooks|TestRecentRecommendationsRequireVisibleBooks' -count=1`
- `go test -tags fts5 ./internal/api -run 'TestLoanSurfacesAreMembershipScoped|TestListActiveLoans|TestListBookLoansReturnsOnlyLoansForBook|TestRouteAuthenticationMiddlewareMatchesClassificationFixture' -count=1`
- `go test -tags fts5 ./internal/db -run 'TestRepositoryUserIDParametersRequirePositiveGuard|TestNoDuplicateMultiLineSQLLiterals|TestSQLiteOnlyQueryAllowList|TestLoanRepository' -count=1`
- `go test -tags fts5 ./internal/api -count=1`
- `go test -tags fts5 ./internal/db -count=1`
- `go test -tags fts5 ./internal/services -count=1`
- `go test -tags fts5 ./internal/contracts -count=1`
- `go test -tags fts5 ./... -count=1`
- `gofmt -l` on touched Go files
- `git diff --check`

## Notes

- Notifications remain open for Phase 6 membership scoping.
- Admin/operator surfaces remain open: source configs, imports, filesystem,
  backups, dependency management, observability exports, and unsafe admin
  endpoints.
- Some services still rely on handler preflights for authorization; the
  completed slice added service-level principal methods where the book,
  user-content, recommendation-list, and loan routes needed SQL-level scoping.
