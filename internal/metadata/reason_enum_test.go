package metadata

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
)

// TestReasonValuesMirrorQuerynormLabels enforces P1-9: every label
// emitted by querynorm.Variants must be in metadata.ReasonValues.
// The metadata side of the mirror is the authoritative enum (it
// includes ReasonISBN, which querynorm doesn't produce); the
// querynorm side must be a subset.
func TestReasonValuesMirrorQuerynormLabels(t *testing.T) {
	t.Parallel()

	reasons := make(map[string]struct{}, len(ReasonValues))
	for _, r := range ReasonValues {
		reasons[r] = struct{}{}
	}

	// Drive Variants with a full-cascade input to maximise label
	// coverage. Compare every emitted label against the Reason enum.
	got := querynorm.Variants("Dune: The Saga (Book 1)", "Frank Herbert")
	for _, v := range got {
		if _, ok := reasons[v.Label]; !ok {
			t.Errorf("querynorm label %q is not in metadata.ReasonValues (drift)", v.Label)
		}
	}

	// Symmetric check: each querynorm.Label* constant maps to a
	// Reason* constant of the same value.
	pairs := []struct{ label, reason string }{
		{querynorm.LabelOriginal, ReasonOriginal},
		{querynorm.LabelStrippedDecoration, ReasonStrippedDecoration},
		{querynorm.LabelStrippedSubtitle, ReasonStrippedSubtitle},
		{querynorm.LabelNoAuthor, ReasonNoAuthor},
	}
	for _, p := range pairs {
		if p.label != p.reason {
			t.Errorf("label/reason mirror drift: querynorm=%q metadata=%q", p.label, p.reason)
		}
	}
}

// TestEveryCandidateReasonLiteralInPackageBelongsToReasonValues is a
// source-level contract: every STRING LITERAL assigned to a
// Candidate.Reason field anywhere in the metadata package must be
// drawn from ReasonValues. Catches the next time someone hard-codes
// "isbn-direct" or similar instead of using the constant.
//
// Identifier values (parameter names like `variantLabel`, or
// already-known constants) are NOT flagged by this contract —
// runtime values are validated by the mirror tests above; this lint
// only fences the easy "type a string in source" footgun.
func TestEveryCandidateReasonLiteralInPackageBelongsToReasonValues(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	pkgDir := filepath.Dir(thisFile)

	allowed := make(map[string]struct{}, len(ReasonValues))
	for _, r := range ReasonValues {
		allowed[r] = struct{}{}
	}

	// Walk every .go file in the package (excluding tests and the
	// querynorm subpackage which has its own enum).
	entries, err := filepath.Glob(filepath.Join(pkgDir, "*.go"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	violations := make([]string, 0)
	for _, path := range entries {
		base := filepath.Base(path)
		if strings.HasSuffix(base, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(fileAST, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			// Look for `Candidate{...Reason: <expr>...}` and
			// `&Candidate{...Reason: <expr>...}`.
			ident, ok := lit.Type.(*ast.Ident)
			if !ok || ident.Name != "Candidate" {
				return true
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				keyIdent, ok := kv.Key.(*ast.Ident)
				if !ok || keyIdent.Name != "Reason" {
					continue
				}
				v, ok := kv.Value.(*ast.BasicLit)
				if !ok || v.Kind != token.STRING {
					// Non-literal expression (Ident,
					// SelectorExpr, etc.) — skip; runtime
					// validation lives elsewhere.
					continue
				}
				unquoted, err := strconv.Unquote(v.Value)
				if err != nil {
					violations = append(violations,
						path+": Candidate.Reason literal "+v.Value+" is not a valid quoted string")
					continue
				}
				if _, ok := allowed[unquoted]; !ok {
					violations = append(violations,
						path+": Candidate.Reason literal "+v.Value+" not in ReasonValues")
				}
			}
			return true
		})
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("Reason enum drift:\n%s", strings.Join(violations, "\n"))
	}
}
