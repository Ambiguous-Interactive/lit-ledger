package main

import (
	"fmt"
	"strings"
)

// lineDiff renders a minimal line-oriented diff of actual vs. want for
// the -check failure message. It is deliberately NOT a hunked/LCS unified
// diff — it prints the entire on-disk body as "-" lines followed by the
// entire freshly generated body as "+" lines, which is enough for an
// operator to see what `make generate-postgres-contract-step` will change.
// Keeping it simple avoids pulling a diff dependency into a leaf generator
// binary. (Named lineDiff, not unifiedDiff, so the name does not oversell
// the format.)
func lineDiff(actual, want string) string {
	var sb strings.Builder
	sb.WriteString("--- on-disk run-block body\n")
	sb.WriteString("+++ generated run-block body\n")
	for _, line := range splitLines(strings.TrimRight(actual, "\n")) {
		fmt.Fprintf(&sb, "-%s\n", line)
	}
	for _, line := range splitLines(strings.TrimRight(want, "\n")) {
		fmt.Fprintf(&sb, "+%s\n", line)
	}
	return sb.String()
}
