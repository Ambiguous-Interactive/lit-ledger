package api

// clientSafeMessage is a no-op marker for strings that are explicitly
// reviewed and approved for inclusion in HTTP response bodies. The AST
// contract in validation_error_detail_contract_test.go walks Message:
// values and flags anything that could embed server-internal text
// (err.Error(), fmt.Sprintf("…%v…", err), string-concat with an error,
// and so on). Wrapping a known-safe expression in clientSafeMessage(...)
// explicitly declares "author reviewed this, it has no server internals"
// and satisfies the contract. Use sparingly; each call site is an
// admission that a human must re-verify safety if the wrapped call ever
// changes.
func clientSafeMessage(s string) string { return s }
