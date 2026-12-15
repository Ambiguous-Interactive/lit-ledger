package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestRuntimeGoDisallowsRawStringVerbInFormattedLogs(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	targetDirs := []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
	}

	files := testutil.WalkGoSourceFiles(t, targetDirs, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatal("no runtime Go files found for log-format contract")
	}

	violations := make([]string, 0)
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		constStrings := collectStringConsts(fileAST)
		violations = append(violations, rawStringVerbLogViolations(path, fileAST, fset, constStrings)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"log-format contract violations:\n%s\n\nFix: use %%q (or explicit escaping/sanitization) for string fields in formatted logs",
			strings.Join(violations, "\n"),
		)
	}
}

func rawStringVerbLogViolations(path string, fileAST *ast.File, fset *token.FileSet, constStrings map[string]string) []string {
	violations := make([]string, 0)
	logFuncAliases := collectLogFuncAliases(fileAST)
	fmtNames, fmtDot, _ := testutil.ImportLocalNames(fileAST, "fmt")

	ast.Inspect(fileAST, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isFormattedLogCall(call, logFuncAliases) {
			call = slogMessageFormatCall(call, fmtNames, fmtDot)
		}
		if call == nil || len(call.Args) == 0 {
			return true
		}

		pos := fset.Position(call.Pos())
		format, resolved := resolveStringExpr(call.Args[0], constStrings)
		if !resolved {
			violations = append(
				violations,
				fmt.Sprintf("%s:%d: non-constant format string is disallowed in formatted log calls", filepath.ToSlash(path), pos.Line),
			)
			return true
		}

		if containsRawStringFormatVerb(format) {
			violations = append(violations, fmt.Sprintf("%s:%d: raw %%s verb is disallowed in formatted log calls", filepath.ToSlash(path), pos.Line))
		}

		return true
	})

	return violations
}

// slogMessageFormatCall catches printf formatting in the message argument of
// structured logger calls. Unrelated formatting is outside this contract.
func slogMessageFormatCall(call *ast.CallExpr, fmtNames map[string]struct{}, fmtDot bool) *ast.CallExpr {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !isLoggerLikeReceiver(sel.X) {
		return nil
	}
	var messageIndex int
	switch sel.Sel.Name {
	case "Debug", "Info", "Warn", "Error":
		messageIndex = 0
	case "DebugContext", "InfoContext", "WarnContext", "ErrorContext":
		messageIndex = 1
	case "Log", "LogAttrs":
		messageIndex = 2
	default:
		return nil
	}

	if len(call.Args) <= messageIndex {
		return nil
	}
	formatted, ok := call.Args[messageIndex].(*ast.CallExpr)
	if !ok {
		return nil
	}
	switch f := formatted.Fun.(type) {
	case *ast.SelectorExpr:
		if pkg, ok := f.X.(*ast.Ident); ok && f.Sel.Name == "Sprintf" {
			if _, imported := fmtNames[pkg.Name]; imported {
				return formatted
			}
		}
	case *ast.Ident:
		if fmtDot && f.Name == "Sprintf" {
			return formatted
		}
	}
	return nil
}

func isFormattedLogCall(call *ast.CallExpr, logFuncAliases map[string]struct{}) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return isFormattedLogSelector(fun)
	case *ast.Ident:
		_, ok := logFuncAliases[fun.Name]
		return ok
	default:
		return false
	}
}

func isFormattedLogSelector(sel *ast.SelectorExpr) bool {
	if sel == nil || sel.Sel == nil {
		return false
	}

	switch sel.Sel.Name {
	case "Printf", "Debugf", "Infof", "Warnf", "Errorf", "Fatalf", "Panicf":
		// candidate logging method
	default:
		return false
	}

	return isLoggerLikeReceiver(sel.X)
}

func collectLogFuncAliases(fileAST *ast.File) map[string]struct{} {
	aliases := map[string]struct{}{}
	ast.Inspect(fileAST, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || ident.Name == "_" || i >= len(n.Rhs) {
					continue
				}
				sel, ok := n.Rhs[i].(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if isFormattedLogSelector(sel) {
					aliases[ident.Name] = struct{}{}
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if name == nil || name.Name == "_" || i >= len(n.Values) {
					continue
				}
				sel, ok := n.Values[i].(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if isFormattedLogSelector(sel) {
					aliases[name.Name] = struct{}{}
				}
			}
		}

		return true
	})

	return aliases
}

func isLoggerLikeReceiver(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		name := strings.ToLower(e.Name)
		return name == "log" || strings.Contains(name, "logger")
	case *ast.SelectorExpr:
		if e.Sel != nil {
			name := strings.ToLower(e.Sel.Name)
			if strings.Contains(name, "logger") {
				return true
			}
		}
		return isLoggerLikeReceiver(e.X)
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return false
		}
		return strings.Contains(strings.ToLower(sel.Sel.Name), "logger")
	default:
		return false
	}
}

func containsRawStringFormatVerb(format string) bool {
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}

		if i+1 < len(format) && format[i+1] == '%' {
			i++
			continue
		}

		for j := i + 1; j < len(format); j++ {
			c := format[j]
			if c == '%' {
				break
			}
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				if c == 's' {
					return true
				}
				i = j
				break
			}
		}
	}

	return false
}
