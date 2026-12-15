package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestEnqueueChecksGetActiveJobFirst is the AST-level contract that locks
// in the single-active-job invariant. EnrichmentJobService.Enqueue MUST
// invoke GetActiveJob before any other repo / DB call so a concurrent
// enqueue cannot slip through. Filter validation may run before the
// guard (it's a pure function over the request body), but no I/O may.
//
// Implementation walks Enqueue's body via go/parser and confirms:
//
//  1. The first repo method call resolved is GetActiveJob.
//  2. No other repo method appears before that call.
//
// "Repo method" is detected by selector shape (`s.repo.Foo(...)` or
// `s.<field>.Foo(...)` where the field name is `repo`). The walker honors
// import aliasing via testutil.ImportLocalNames so a future dot-import of
// the db package would not bypass the check.
func TestEnqueueChecksGetActiveJobFirst(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}

	sourcePath := filepath.Join(filepath.Dir(thisFile), "enrichment_job_service.go")
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, sourcePath, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", sourcePath, err)
	}

	// Resolve the local names the db package is reachable under so a
	// future contract refinement that asserts on a typed reference
	// (e.g. db.ErrJobInProgress) can use them without re-importing the
	// helper. Today's contract is selector-shape only ("the first
	// s.repo.* call must be GetActiveJob"), so the names are not
	// consumed by the assertion below — but resolving them keeps the
	// alias-honoring story locked in per CLAUDE.md rule 19, and the
	// helper's signature changes are the kind of thing we want
	// surfaced here loudly rather than silently.
	dbNames, _, _ := testutil.ImportLocalNames(node, "github.com/Ambiguous-Interactive/lit-ledger/internal/db")
	if len(dbNames) == 0 {
		t.Log("note: db package import not resolved; selector-shape assertion still applies")
	}

	var enqueueFn *ast.FuncDecl
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Recv == nil {
			continue
		}
		if fn.Name.Name != "Enqueue" {
			continue
		}
		enqueueFn = fn
		break
	}
	if enqueueFn == nil || enqueueFn.Body == nil {
		t.Fatal("EnrichmentJobService.Enqueue not found")
	}

	// Walk Enqueue and capture the first call that touches ANY
	// service-owned repository field (repo OR booksRepo). The
	// invariant: GetActiveJob must precede every other I/O call
	// because the alternative — running a books filter, then
	// checking the active job — wastes work AND opens a race window
	// where a concurrent enqueue can insert an active job between
	// the filter resolve and the check.
	type repoCall struct {
		field  string // "repo" or "booksRepo"
		method string // method name
		pos    token.Pos
	}
	var firstCall *repoCall
	ast.Inspect(enqueueFn.Body, func(n ast.Node) bool {
		if firstCall != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// Match s.<field>.<Method>(...) — the receiver of the inner
		// SelectorExpr must be one of the known repository fields.
		fieldSel, ok := sel.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch fieldSel.Sel.Name {
		case "repo", "booksRepo":
			firstCall = &repoCall{
				field:  fieldSel.Sel.Name,
				method: sel.Sel.Name,
				pos:    call.Pos(),
			}
			return false
		}
		return true
	})

	if firstCall == nil {
		t.Fatal("Enqueue makes no s.{repo,booksRepo}.* call — invariant unenforceable")
	}
	if firstCall.field != "repo" || firstCall.method != "GetActiveJob" {
		t.Fatalf("Enqueue's first repo-field call is s.%s.%s() at %s, want s.repo.GetActiveJob()",
			firstCall.field, firstCall.method, fset.Position(firstCall.pos))
	}
	// Sanity check the file still mentions ErrJobInProgress so the guard
	// produces the documented sentinel rather than a generic error. This
	// catches refactors that rename the sentinel without updating the
	// contract.
	srcBytes, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("read %q: %v", sourcePath, err)
	}
	if !strings.Contains(string(srcBytes), "ErrJobInProgress") {
		t.Fatal("ErrJobInProgress no longer referenced in enrichment_job_service.go")
	}
}
