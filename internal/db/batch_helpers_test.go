package db

import (
	"reflect"
	"testing"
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
