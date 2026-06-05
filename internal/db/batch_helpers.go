package db

import (
	"sort"
	"strings"
)

const maxBatchQueryParams = 500

func uniqueInt64s(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	unique := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	return unique
}

func sortedUniqueInt64s(ids []int64) []int64 {
	unique := uniqueInt64s(ids)
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	return unique
}

func forEachInt64Batch(ids []int64, fn func([]int64) error) error {
	for start := 0; start < len(ids); start += maxBatchQueryParams {
		end := start + maxBatchQueryParams
		if end > len(ids) {
			end = len(ids)
		}
		if err := fn(ids[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func int64InClauseArgs(ids []int64) (string, []any) {
	unique := uniqueInt64s(ids)
	placeholders := make([]string, len(unique))
	args := make([]any, len(unique))
	for i, id := range unique {
		placeholders[i] = "?"
		args[i] = id
	}
	return strings.Join(placeholders, ", "), args
}
