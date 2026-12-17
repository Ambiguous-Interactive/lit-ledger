package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestStartMethodsUseContextParameter rejects any method named "Start" with a
// receiver that accepts a context.Context parameter but ignores it. A
// long-running service that drops its lifecycle ctx silently loses its
// observability values (and, before rule 41, rooted workers at a bare
// context.Background()); the canonical fix is to derive the worker/scheduler
// root from the ctx via detachedWorkerContext (context.WithoutCancel) so
// observability propagates while Stop()/Shutdown() stays the terminator.
//
// The walker uses go/parser/AST (rule 17), walks via
// testutil.WalkGoSourceFiles to honor the canonical skip list (rule 23), and
// resolves the local name(s) of the "context" import via
// testutil.ImportLocalNames (honoring dot-imports, rule 19) so aliased or
// dot-imported context packages are handled. A parameter named "_" is
// explicitly allowed (the method opts out of the ctx by design).
func TestStartMethodsUseContextParameter(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	servicesDir := filepath.Dir(thisFile)

	files := testutil.WalkGoSourceFiles(t, []string{servicesDir}, testutil.WalkOptions{})

	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		if filepath.Dir(path) != servicesDir {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		ctxNames := contextLocalNames(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if !isStartMethodWithContext(fn, ctxNames) {
				continue
			}
			ctxParamNames := startContextParamNames(fn, ctxNames)
			if startMethodUsesContext(fn, ctxParamNames) {
				continue
			}
			pos := fset.Position(fn.Pos())
			violations = append(violations,
				pos.String()+": method "+fn.Name.Name+" accepts a context.Context but ignores it")
		}
	}

	if len(violations) > 0 {
		t.Fatalf(
			"Start(ctx) methods MUST use their context parameter (name it _ to opt out, or derive worker roots via detachedWorkerContext):\n%s",
			strings.Join(violations, "\n"),
		)
	}
}

// contextLocalNames returns the set of local identifiers under which the
// standard-library "context" package is reachable in file, accounting for a
// dot-import (which surfaces context.Context as the bare ident "Context").
func contextLocalNames(file *ast.File) map[string]struct{} {
	names, dotImported, _ := testutil.ImportLocalNames(file, "context")
	out := make(map[string]struct{}, len(names)+1)
	for n := range names {
		out[n] = struct{}{}
	}
	if dotImported {
		// `. "context"` exposes Context as a bare identifier.
		out["."] = struct{}{}
	}
	return out
}

// isContextType reports whether expr denotes context.Context given the local
// names the "context" package is bound to. Handles the qualified form
// (pkg.Context) and, when context is dot-imported, the bare form (Context).
func isContextType(expr ast.Expr, ctxNames map[string]struct{}) bool {
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		if t.Sel == nil || t.Sel.Name != "Context" {
			return false
		}
		pkgIdent, ok := t.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, named := ctxNames[pkgIdent.Name]
		return named
	case *ast.Ident:
		if t.Name != "Context" {
			return false
		}
		_, dot := ctxNames["."]
		return dot
	}
	return false
}

// isStartMethodWithContext reports whether fn is a method (has a receiver)
// named "Start" with at least one context.Context parameter.
func isStartMethodWithContext(fn *ast.FuncDecl, ctxNames map[string]struct{}) bool {
	if fn.Name == nil || fn.Name.Name != "Start" || fn.Recv == nil {
		return false
	}
	if fn.Type == nil || fn.Type.Params == nil {
		return false
	}
	for _, field := range fn.Type.Params.List {
		if isContextType(field.Type, ctxNames) {
			return true
		}
	}
	return false
}

// startContextParamNames returns the set of parameter identifiers whose type
// is context.Context. A parameter named "_" is excluded so the contract treats
// it as an explicit opt-out (an unnamed context param yields an empty set,
// also treated as opt-out by startMethodUsesContext).
func startContextParamNames(fn *ast.FuncDecl, ctxNames map[string]struct{}) map[string]struct{} {
	out := map[string]struct{}{}
	if fn.Type == nil || fn.Type.Params == nil {
		return out
	}
	for _, field := range fn.Type.Params.List {
		if !isContextType(field.Type, ctxNames) {
			continue
		}
		for _, name := range field.Names {
			if name == nil || name.Name == "_" {
				continue
			}
			out[name.Name] = struct{}{}
		}
	}
	return out
}

// startMethodUsesContext reports whether the function body references at least
// one of the named context parameters. An empty ctxParamNames set means every
// context param was named "_" (or unnamed) — an explicit opt-out — which
// counts as "uses" so the contract does not flag deliberate ignores.
func startMethodUsesContext(fn *ast.FuncDecl, ctxParamNames map[string]struct{}) bool {
	if len(ctxParamNames) == 0 {
		return true
	}
	if fn.Body == nil {
		return false
	}
	used := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if _, match := ctxParamNames[ident.Name]; match {
			used = true
			return false
		}
		return true
	})
	return used
}
