package db

import (
	"reflect"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestBatchHelpersNormalizeAndBoundInt64Batches(t *testing.T) {
	t.Parallel()

	if got := sortedUniqueInt64s([]int64{5, 3, 5, -1, 3}); !reflect.DeepEqual(got, []int64{-1, 3, 5}) {
		t.Fatalf("sortedUniqueInt64s() = %v, want [-1 3 5]", got)
	}

	ids := make([]int64, maxBatchQueryParams*2+1)
	for i := range ids {
		ids[i] = int64(i)
	}
	var sizes []int
	if err := forEachInt64Batch(ids, func(batch []int64) error {
		sizes = append(sizes, len(batch))
		if len(batch) > maxBatchQueryParams {
			t.Fatalf("batch len = %d, want <= %d", len(batch), maxBatchQueryParams)
		}
		return nil
	}); err != nil {
		t.Fatalf("forEachInt64Batch returned error: %v", err)
	}
	wantSizes := []int{maxBatchQueryParams, maxBatchQueryParams, 1}
	if !reflect.DeepEqual(sizes, wantSizes) {
		t.Fatalf("batch sizes = %v, want %v", sizes, wantSizes)
	}

	placeholders, args := int64InClauseArgs([]int64{2, 2, 1})
	if placeholders != "?, ?" {
		t.Fatalf("placeholders = %q, want %q", placeholders, "?, ?")
	}
	if !reflect.DeepEqual(args, []any{int64(2), int64(1)}) {
		t.Fatalf("args = %#v, want [2 1]", args)
	}
}

func TestLibraryIDsIncludingLegacyDefault(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ids  []int64
		want []int64
	}{
		{
			name: "empty",
			ids:  nil,
			want: []int64{},
		},
		{
			name: "default includes legacy zero",
			ids:  []int64{models.DefaultLibraryID},
			want: []int64{0, models.DefaultLibraryID},
		},
		{
			name: "legacy zero normalizes to default and preserves legacy match",
			ids:  []int64{0},
			want: []int64{0, models.DefaultLibraryID},
		},
		{
			name: "other libraries unchanged",
			ids:  []int64{7, 2, 7},
			want: []int64{2, 7},
		},
		{
			name: "mixed",
			ids:  []int64{7, 0, models.DefaultLibraryID, -1},
			want: []int64{-1, 0, models.DefaultLibraryID, 7},
		},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := libraryIDsIncludingLegacyDefault(tt.ids); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("libraryIDsIncludingLegacyDefault(%v) = %v, want %v", tt.ids, got, tt.want)
			}
		})
	}
}

func TestLibraryFilterSQLKeepsZeroUnscoped(t *testing.T) {
	t.Parallel()

	where, args := libraryFilterSQL("b.library_id", 0)
	if where != "" || args != nil {
		t.Fatalf("libraryFilterSQL(0) = %q %#v, want unscoped empty filter", where, args)
	}

	where, args = libraryFilterSQL("b.library_id", models.DefaultLibraryID)
	if where != " AND (b.library_id = ? OR b.library_id = 0)" {
		t.Fatalf("libraryFilterSQL(default) where = %q, want default plus legacy-zero filter", where)
	}
	if !reflect.DeepEqual(args, []any{models.DefaultLibraryID}) {
		t.Fatalf("libraryFilterSQL(default) args = %#v, want default library id", args)
	}
}
