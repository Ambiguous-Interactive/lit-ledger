package db

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// TestIsUniqueConstraintErrPostgresTyped pins the Postgres typed-error
// branch of IsUniqueConstraintErr added alongside the EnrichmentJobsRepository
// dual-DB contract slice (Phase 3). Before that change the helper only
// recognized SQLite UNIQUE violations, which silently broke production
// CreateJob's ErrDuplicate mapping on Postgres (the
// idx_enrichment_jobs_one_active partial unique index from migration 024
// is the only call site that depends on this classification today).
//
// The cases cover:
//   - the SQLSTATE 23505 (unique_violation) → ErrDuplicate path,
//   - sibling 23-class SQLSTATEs (23503 foreign_key_violation,
//     23514 check_violation, 23502 not_null_violation) that MUST NOT
//     be misclassified as ErrDuplicate,
//   - the Postgres English message substring fallback that catches a
//     hypothetical future driver shape where the typed error is dropped,
//   - the SQLite English message fallbacks (still wired the same way),
//   - and the nil / unrelated-string negative cases.
func TestIsUniqueConstraintErrPostgresTyped(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "nil",
			err:  nil,
			want: false,
		},
		{
			name: "pgconn unique violation",
			err:  &pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint \"some_idx\""},
			want: true,
		},
		{
			name: "pgconn unique violation wrapped",
			err:  fmt.Errorf("repo: insert: %w", &pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint \"some_idx\""}),
			want: true,
		},
		{
			name: "pgconn foreign key violation must not classify as unique",
			err:  &pgconn.PgError{Code: "23503", Message: "insert or update on table \"x\" violates foreign key constraint \"y\""},
			want: false,
		},
		{
			name: "pgconn check violation must not classify as unique",
			err:  &pgconn.PgError{Code: "23514", Message: "new row for relation \"x\" violates check constraint \"y\""},
			want: false,
		},
		{
			name: "pgconn not null violation must not classify as unique",
			err:  &pgconn.PgError{Code: "23502", Message: "null value in column \"x\" of relation \"y\" violates not-null constraint"},
			want: false,
		},
		{
			// Adversarial worst case: a non-23505 typed pgconn.PgError
			// whose Message happens to embed the unique-violation
			// phrase. The substring fallback MUST NOT classify it as
			// unique because the typed Code is authoritative. Real
			// Postgres never produces this shape, but a hostile fake
			// or future driver could; the gating in
			// IsUniqueConstraintErr (return immediately on typed
			// classification) is the defense.
			name: "pgconn non-unique code with unique-shaped message must not classify as unique",
			err:  &pgconn.PgError{Code: "23503", Message: "duplicate key value violates unique constraint \"some_idx\" (forged)"},
			want: false,
		},
		{
			name: "postgres english substring fallback",
			err:  errors.New("ERROR: duplicate key value violates unique constraint \"some_idx\" (SQLSTATE 23505)"),
			want: true,
		},
		{
			name: "sqlite english substring fallback uppercase",
			err:  errors.New("constraint failed: UNIQUE constraint failed: some_table.col (1555)"),
			want: true,
		},
		{
			name: "sqlite english substring fallback prefix form",
			err:  errors.New("UNIQUE constraint failed: some_table.col (2067)"),
			want: true,
		},
		{
			name: "unrelated error",
			err:  errors.New("some unrelated repository failure"),
			want: false,
		},
		{
			name: "english phrase that mentions unique but not the failure shape",
			err:  errors.New("the unique key must be set before insert"),
			want: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsUniqueConstraintErr(tc.err); got != tc.want {
				t.Fatalf("IsUniqueConstraintErr(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
