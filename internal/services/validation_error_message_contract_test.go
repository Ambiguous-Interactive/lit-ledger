package services

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestServicesValidationErrorMessageIsLiteral walks every non-test Go file
// in the services package and flags any composite struct literal whose
// Message field value is anything other than a basic string literal (or a
// concatenation of basic string literals). Service-layer ValidationError
// values are returned through handleError straight to clients, so any
// dynamic Message text risks leaking server internals (filesystem paths,
// SQL state, raw error text).
//
// This is intentionally STRICTER than the API-side contract
// (validation_error_detail_contract_test.go): there is no
// `clientSafeMessage(...)` escape hatch here. Service validators know
// their callers are programmatic. If a service site genuinely needs to
// surface contextual data, it must:
//
//  1. Keep Message as a pure literal describing the failure mode, and
//  2. Route the dynamic text through ValidationError.Detail (logged
//     server-side by the API handleError function, never serialized).
//
// Rules implemented in servicesMessageContractViolations:
//   - Message: "literal"                                               OK
//   - Message: "a" + "b"                                               OK (constant fold)
//   - Message: someConst                                               REJECTED
//   - Message: fmt.Sprintf(...)                                        REJECTED
//   - Message: err.Error()                                             REJECTED
//   - Message: "prefix: " + something                                  REJECTED
//
// The walker covers `&ValidationError{...}`, `ValidationError{...}`, and
// any other composite literal in this package whose key happens to be
// `Message` — it does not type-check, but in this package the only
// Message field on a composite literal in non-test code is on
// ValidationError, and that's exactly the contract we want to lock.
func TestServicesValidationErrorMessageIsLiteral(t *testing.T) {
	t.Parallel()

	fset, files := parseServicesPackageNonTestFiles(t, ".")

	var violations []servicesMessageContractViolation
	for _, file := range files {
		violations = append(violations, servicesMessageContractViolations(fset, file)...)
	}

	if len(violations) == 0 {
		return
	}

	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Pos.Filename != violations[j].Pos.Filename {
			return violations[i].Pos.Filename < violations[j].Pos.Filename
		}
		return violations[i].Pos.Line < violations[j].Pos.Line
	})

	msgs := make([]string, 0, len(violations))
	for _, v := range violations {
		msgs = append(msgs, v.Line)
	}
	t.Fatalf("services Message: must be a string literal (no dynamic content); route runtime data to Detail:\n%s", strings.Join(msgs, "\n"))
}

// servicesMessageContractViolation describes a single flagged Message: expression.
type servicesMessageContractViolation struct {
	Pos  token.Position
	Line string
}

// parseServicesPackageNonTestFiles is the services-package equivalent of
// internal/api/package_scan_helper_test.go's parsePackagesByFileName, kept
// inline (and minimal) so the services package does not take a test-only
// dependency on internal/api.
func parseServicesPackageNonTestFiles(t *testing.T, dir string) (*token.FileSet, []*ast.File) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	fset := token.NewFileSet()
	var files []*ast.File
	matched := 0

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		matched++
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		files = append(files, file)
	}

	if matched == 0 {
		t.Fatalf("no non-test Go files matched in %q", dir)
	}
	return fset, files
}

// servicesMessageContractViolations walks an *ast.File and returns every
// composite-literal Message: value whose expression is not a pure string
// literal (or concatenation of pure string literals).
func servicesMessageContractViolations(fset *token.FileSet, file *ast.File) []servicesMessageContractViolation {
	var out []servicesMessageContractViolation
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			keyIdent, ok := kv.Key.(*ast.Ident)
			if !ok || keyIdent.Name != "Message" {
				continue
			}
			if reason, bad := servicesMessageValueIsUnsafe(kv.Value); bad {
				pos := fset.Position(kv.Value.Pos())
				out = append(out, servicesMessageContractViolation{
					Pos: pos,
					Line: fmt.Sprintf(
						"%s:%d: services-layer Message must be a string literal (%s); route dynamic content to Detail or convert to a pure literal",
						pos.Filename, pos.Line, reason,
					),
				})
			}
		}
		return true
	})
	return out
}

// servicesMessageValueIsUnsafe returns (reason, true) if the expression is
// anything other than a basic string literal (or concatenation of basic
// string literals), otherwise ("", false).
func servicesMessageValueIsUnsafe(expr ast.Expr) (string, bool) {
	if isPureStringLiteralExpr(expr) {
		return "", false
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "non-string literal", true
		}
		return "", false
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "non-concatenation binary expression", true
		}
		return "string-concatenation contains non-literal operand", true
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			if pkgIdent, ok := sel.X.(*ast.Ident); ok && sel.Sel != nil {
				return fmt.Sprintf("calls %s.%s — services Message cannot embed dynamic content", pkgIdent.Name, sel.Sel.Name), true
			}
			if sel.Sel != nil {
				return fmt.Sprintf("calls .%s — services Message cannot embed dynamic content", sel.Sel.Name), true
			}
		}
		if ident, ok := e.Fun.(*ast.Ident); ok {
			return fmt.Sprintf("calls %s(...) — services Message cannot embed dynamic content", ident.Name), true
		}
		return "function call — services Message cannot embed dynamic content", true
	case *ast.Ident:
		return fmt.Sprintf("references identifier %q — services Message must be inline literal", e.Name), true
	case *ast.SelectorExpr:
		return "references a selector expression — services Message must be inline literal", true
	case *ast.ParenExpr:
		return servicesMessageValueIsUnsafe(e.X)
	}
	return "non-literal expression", true
}

// isPureStringLiteralExpr reports whether expr is a basic string literal
// or a chain of `+` concatenations whose every leaf is a basic string
// literal. Parentheses are transparent.
func isPureStringLiteralExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return false
		}
		return isPureStringLiteralExpr(e.X) && isPureStringLiteralExpr(e.Y)
	case *ast.ParenExpr:
		return isPureStringLiteralExpr(e.X)
	default:
		return false
	}
}
