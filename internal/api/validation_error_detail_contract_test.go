package api

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestValidationErrorMessageNoRawErrorEcho walks every non-test Go file in
// this package and flags any composite struct literal whose Message field
// value could embed server-internal text (err.Error(), fmt.Sprintf with an
// error argument, string concatenation wrapping .Error(), etc.). This is
// the "raw error text echoed into a client-visible Message" anti-pattern —
// code should route internal error text to services.ValidationError.Detail
// (logged server-side, never serialized) and craft a client-safe Message
// manually.
//
// Rules (see messageContractViolations for the implementation):
//  1. Any `.Error()` call anywhere in the Message expression tree — flag.
//     This covers `err.Error()`, `foo.Bar().Error()`, `(*e).Error()`,
//     `fmt.Errorf(...).Error()`, `"prefix: " + err.Error()`, etc.
//  2. Any `fmt.Sprintf` / `fmt.Errorf` whose arg list contains any
//     identifier or selector expression (not a basic literal) — flag.
//     Any non-literal arg could be an error value being echoed.
//
// Escape hatch: wrap the Message expression in clientSafeMessage(...) to
// declare that a human reviewed the expression and confirmed it contains
// no server internals. See client_safe_message.go for the marker.
//
// The rule covers &services.ValidationError{Message: err.Error()},
// services.ValidationError{Message: err.Error()}, testResultDTO{Message:
// err.Error()}, ErrorDetail{Message: err.Error()}, and every other struct
// literal shape in this package that exposes a Message field.
func TestValidationErrorMessageNoRawErrorEcho(t *testing.T) {
	t.Parallel()

	fset, pkgs := parsePackagesByFileName(t, ".", func(name string) bool {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	})

	var violations []messageContractViolation
	for _, files := range pkgs {
		for _, file := range files {
			violations = append(violations, messageContractViolations(fset, file)...)
		}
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
	t.Fatalf("Message: raw-error-echo anti-pattern detected:\n%s", strings.Join(msgs, "\n"))
}

// messageContractViolation describes a single flagged Message: expression.
type messageContractViolation struct {
	Pos  token.Position
	Line string
}

// messageContractViolations walks an *ast.File and returns every
// composite-literal Message: value that fails the anti-pattern rule.
// Factored out so the unit test (validation_error_detail_contract_unit_test.go)
// can drive it against synthetic source.
func messageContractViolations(fset *token.FileSet, file *ast.File) []messageContractViolation {
	fmtNames, fmtDot, _ := testutil.ImportLocalNames(file, "fmt")

	var out []messageContractViolation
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
			if reason, bad := messageValueIsUnsafe(kv.Value, fmtNames, fmtDot); bad {
				pos := fset.Position(kv.Value.Pos())
				out = append(out, messageContractViolation{
					Pos: pos,
					Line: fmt.Sprintf(
						"%s:%d: Message value is unsafe (%s); route internal text to Detail, craft a client-safe literal, or wrap in clientSafeMessage(...)",
						pos.Filename, pos.Line, reason,
					),
				})
			}
		}
		return true
	})
	return out
}

// messageValueIsUnsafe returns (reason, true) if the expression could embed
// server-internal text, otherwise ("", false).
//
// Approval: if the outermost expression is `clientSafeMessage(<anything>)`,
// the author has explicitly declared the wrapped expression safe; do not
// descend.
//
// fmtNames holds every local ident bound to the "fmt" package in the
// enclosing file (default "fmt", aliases, etc.). fmtDot is true when
// the file dot-imports fmt, in which case bare Sprintf/Errorf calls
// also resolve to fmt.
func messageValueIsUnsafe(expr ast.Expr, fmtNames map[string]struct{}, fmtDot bool) (string, bool) {
	if isClientSafeMessageCall(expr) {
		return "", false
	}

	var reason string
	ast.Inspect(expr, func(n ast.Node) bool {
		if reason != "" {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		// Nested clientSafeMessage(...) also counts as approved for the
		// subtree: stop descending into its argument.
		if isClientSafeMessageCall(call) {
			return false
		}

		// Selector form: <fmt>.Sprintf / <fmt>.Errorf where <fmt> is any
		// local ident bound to the fmt package.
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil {
			if sel.Sel.Name == "Error" && len(call.Args) == 0 {
				reason = "contains a .Error() call"
				return false
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if _, isFmt := fmtNames[pkgIdent.Name]; !isFmt {
				return true
			}
			if sel.Sel.Name != "Sprintf" && sel.Sel.Name != "Errorf" {
				return true
			}
			for _, arg := range call.Args {
				if !isLiteralArg(arg) {
					reason = fmt.Sprintf("calls fmt.%s with a non-literal argument", sel.Sel.Name)
					return false
				}
			}
			return true
		}

		// Dot-import form: bare Sprintf/Errorf resolve to fmt.
		if fmtDot {
			ident, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			if ident.Name != "Sprintf" && ident.Name != "Errorf" {
				return true
			}
			for _, arg := range call.Args {
				if !isLiteralArg(arg) {
					reason = fmt.Sprintf("calls fmt.%s with a non-literal argument", ident.Name)
					return false
				}
			}
		}
		return true
	})
	if reason != "" {
		return reason, true
	}
	return "", false
}

// isClientSafeMessageCall reports whether expr is `clientSafeMessage(...)`.
func isClientSafeMessageCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == "clientSafeMessage"
}

// isLiteralArg reports whether arg is a basic literal or a concatenation of
// basic literals (handled recursively via BinaryExpr). Anything else — an
// identifier, selector, call — is treated as "could be an error".
func isLiteralArg(arg ast.Expr) bool {
	switch a := arg.(type) {
	case *ast.BasicLit:
		return true
	case *ast.BinaryExpr:
		if a.Op != token.ADD {
			return false
		}
		return isLiteralArg(a.X) && isLiteralArg(a.Y)
	case *ast.ParenExpr:
		return isLiteralArg(a.X)
	default:
		return false
	}
}
