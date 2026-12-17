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

// TestByValueValidatorsReturnModifiedStruct rejects any package-local
// validate*/normalize* function that
//
//	(a) takes a struct parameter BY VALUE (non-pointer, non-interface,
//	    non-builtin identifier — i.e. a struct type within this package), and
//	(b) writes to one of that parameter's fields (param.Field = …),
//
// but does NOT also return that parameter's type (either T or *T).
// Writing to a by-value struct copy and not returning it discards the
// mutation — the calling site sees the pre-write state. The bug
// surfaced in validateOIDCProviderIdentity prior to this refactor,
// which silently dropped the normalized email.
//
// The walker uses go/parser/AST (rule 17) and is intentionally
// conservative: only top-level FuncDecls in non-test files of this
// package are inspected; calls go through testutil.WalkGoSourceFiles to
// honor the canonical skip list (rule 23). Pointers, interfaces, and
// non-identifier types (selectors like models.User) are skipped because
// pointer mutation is visible to the caller and interface/method-call
// shape is outside the by-value-write class.
//
// Known limitation: this matcher is scope-naive. Any function that
// introduces a local var shadowing the param name will trigger this
// contract (writes to the local look identical to writes on the
// parameter in the AST). The simplest workaround is to rename either
// the local or the parameter. If false positives accumulate, replace
// with a scope-aware walker.
func TestByValueValidatorsReturnModifiedStruct(t *testing.T) {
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
		node, err := parser.ParseFile(fset, path, nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		violations = append(violations, byValueWriterViolations(fset, node)...)
	}

	if len(violations) > 0 {
		t.Fatalf(
			"by-value validate*/normalize* functions MUST return the modified struct (T or *T) (else the caller sees a discarded copy):\n%s",
			strings.Join(violations, "\n"),
		)
	}
}

// byValueWriterViolations scans top-level FuncDecls in file and returns
// a formatted violation line for each function that fits the pattern
// described in TestByValueValidatorsReturnModifiedStruct.
func byValueWriterViolations(fset *token.FileSet, file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Recv != nil {
			continue
		}
		name := fn.Name.Name
		if !strings.HasPrefix(name, "validate") && !strings.HasPrefix(name, "normalize") {
			continue
		}
		if fn.Type == nil || fn.Type.Params == nil {
			continue
		}

		// Collect by-value struct parameters: ident-typed, not pointer,
		// not interface, not array/map/chan. We treat "struct type within
		// this package" as "non-builtin identifier" — the parser cannot
		// type-check, but this captures the relevant authoring shape.
		type byValParam struct {
			Name string
			Type string
		}
		var byValParams []byValParam
		for _, field := range fn.Type.Params.List {
			ident, ok := field.Type.(*ast.Ident)
			if !ok {
				continue
			}
			if isLikelyBuiltinTypeName(ident.Name) {
				continue
			}
			for _, n := range field.Names {
				if n == nil {
					continue
				}
				byValParams = append(byValParams, byValParam{Name: n.Name, Type: ident.Name})
			}
		}
		if len(byValParams) == 0 {
			continue
		}

		// Collect return types (as identifier name strings) so we can
		// confirm the modified type is propagated. Accept both T and
		// *T return shapes; either gives the caller a chance to observe
		// the post-mutation state (T propagates the modified copy
		// directly; *T returns a pointer to the locally constructed
		// value). Other shapes (selectors like models.User, slice
		// returns) are not relevant — the matcher only fires for
		// in-package non-builtin ident-typed by-value params.
		returnTypes := map[string]struct{}{}
		if fn.Type.Results != nil {
			for _, field := range fn.Type.Results.List {
				switch typ := field.Type.(type) {
				case *ast.Ident:
					returnTypes[typ.Name] = struct{}{}
				case *ast.StarExpr:
					if ident, ok := typ.X.(*ast.Ident); ok {
						returnTypes[ident.Name] = struct{}{}
					}
				}
			}
		}

		// Walk the body. For each AssignStmt whose LHS is paramIdent.Field,
		// flag the function if the paramIdent's type is not in returnTypes.
		if fn.Body == nil {
			continue
		}
		paramTypeByName := map[string]string{}
		for _, p := range byValParams {
			paramTypeByName[p.Name] = p.Type
		}

		flagged := map[string]struct{}{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for _, lhs := range assign.Lhs {
				sel, ok := lhs.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				xIdent, ok := sel.X.(*ast.Ident)
				if !ok {
					continue
				}
				ptype, isParam := paramTypeByName[xIdent.Name]
				if !isParam {
					continue
				}
				if _, returned := returnTypes[ptype]; returned {
					continue
				}
				flagged[xIdent.Name] = struct{}{}
			}
			return true
		})

		for paramName := range flagged {
			pos := fset.Position(fn.Pos())
			out = append(out, formatByValueWriterViolation(pos, name, paramName, paramTypeByName[paramName]))
		}
	}
	return out
}

func formatByValueWriterViolation(pos token.Position, fnName, paramName, paramType string) string {
	return pos.String() + ": function " + fnName + " writes to by-value parameter " + paramName + " (" + paramType + ") but does not return " + paramType + " or *" + paramType
}

// isLikelyBuiltinTypeName returns true for the predeclared Go types we
// want the walker to skip. The walker only sees identifier-typed
// parameters (not selectors), so this list covers the common builtin
// shapes encountered in this package's validators.
func isLikelyBuiltinTypeName(name string) bool {
	switch name {
	case "string", "bool", "byte", "rune",
		"int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64",
		"complex64", "complex128",
		"any", "error":
		return true
	}
	return false
}
