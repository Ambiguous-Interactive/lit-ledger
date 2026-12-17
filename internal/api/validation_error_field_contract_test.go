package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestAPIValidationErrorFieldIsClientFacing(t *testing.T) {
	t.Parallel()

	fset, pkgs := parsePackagesByFileName(t, ".", func(name string) bool {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	})

	var violations []apiFieldContractViolation
	for _, files := range pkgs {
		for _, file := range files {
			violations = append(violations, apiFieldContractViolations(fset, file)...)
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
	for _, violation := range violations {
		msgs = append(msgs, violation.Line)
	}
	t.Fatalf("API ValidationError.Field values must match client-facing request fields:\n%s", strings.Join(msgs, "\n"))
}

type apiFieldContractViolation struct {
	Pos  token.Position
	Line string
}

func apiFieldContractViolations(fset *token.FileSet, file *ast.File) []apiFieldContractViolation {
	var out []apiFieldContractViolation
	servicesNames, servicesDot, _ := testutil.ImportLocalNames(file, "github.com/Ambiguous-Interactive/lit-ledger/internal/services")
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if !isServicesValidationErrorComposite(lit, servicesNames, servicesDot) {
			return true
		}
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				pos := fset.Position(elt.Pos())
				out = append(out, apiFieldContractViolation{
					Pos:  pos,
					Line: fmt.Sprintf("%s:%d: services.ValidationError literals must use keyed fields so Field can be audited", pos.Filename, pos.Line),
				})
				continue
			}
			keyIdent, ok := kv.Key.(*ast.Ident)
			if !ok || keyIdent.Name != "Field" {
				continue
			}
			if violation, bad := apiValidationFieldExprViolation(fset, kv.Value); bad {
				out = append(out, violation)
			}
		}
		return true
	})
	return out
}

func isServicesValidationErrorComposite(lit *ast.CompositeLit, servicesNames map[string]struct{}, servicesDot bool) bool {
	switch typ := lit.Type.(type) {
	case *ast.SelectorExpr:
		x, ok := typ.X.(*ast.Ident)
		if !ok || typ.Sel == nil || typ.Sel.Name != "ValidationError" {
			return false
		}
		_, ok = servicesNames[x.Name]
		return ok
	case *ast.Ident:
		return servicesDot && typ.Name == "ValidationError"
	default:
		return false
	}
}

func apiValidationFieldExprViolation(fset *token.FileSet, expr ast.Expr) (apiFieldContractViolation, bool) {
	fieldLit, ok := expr.(*ast.BasicLit)
	if ok && fieldLit.Kind == token.STRING {
		return apiValidationFieldLiteralViolation(fset, fieldLit)
	}

	call, ok := expr.(*ast.CallExpr)
	if !ok {
		pos := fset.Position(expr.Pos())
		return apiFieldContractViolation{
			Pos:  pos,
			Line: fmt.Sprintf("%s:%d: dynamic Field expressions must go through apiValidationField(...)", pos.Filename, pos.Line),
		}, true
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "apiValidationField" {
		pos := fset.Position(expr.Pos())
		return apiFieldContractViolation{
			Pos:  pos,
			Line: fmt.Sprintf("%s:%d: dynamic Field expressions must go through apiValidationField(...)", pos.Filename, pos.Line),
		}, true
	}
	if len(call.Args) == 1 {
		if fieldLit, ok := call.Args[0].(*ast.BasicLit); ok && fieldLit.Kind == token.STRING {
			return apiValidationFieldLiteralViolation(fset, fieldLit)
		}
	}
	return apiFieldContractViolation{}, false
}

func apiValidationFieldLiteralViolation(fset *token.FileSet, fieldLit *ast.BasicLit) (apiFieldContractViolation, bool) {
	fieldName, err := strconv.Unquote(fieldLit.Value)
	if err != nil {
		pos := fset.Position(fieldLit.Pos())
		return apiFieldContractViolation{
			Pos:  pos,
			Line: fmt.Sprintf("%s:%d: Field literal could not be parsed: %v", pos.Filename, pos.Line, err),
		}, true
	}
	if apiValidationFieldNameIsClientFacing(fieldName) {
		return apiFieldContractViolation{}, false
	}
	pos := fset.Position(fieldLit.Pos())
	return apiFieldContractViolation{
		Pos:  pos,
		Line: fmt.Sprintf("%s:%d: Field %q must be lower-camel, dotted lower-camel, or the exact lower-snake query name", pos.Filename, pos.Line, fieldName),
	}, true
}

func TestAPIValidationFieldNameIsClientFacing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "lower camel", in: "bookInstanceId", want: true},
		{name: "dotted lower camel", in: "stepData.calibre.enabled", want: true},
		{name: "allowlisted lower snake query", in: "config_id", want: true},
		{name: "mixed snake rejected", in: "config_ID", want: false},
		{name: "double snake rejected", in: "config__id", want: false},
		{name: "trailing snake rejected", in: "config_", want: false},
		{name: "snake model mix rejected", in: "book_InstanceID", want: false},
		{name: "exported field", in: "BookInstanceID", want: false},
		{name: "empty segment", in: "filter.", want: false},
		{name: "leading underscore", in: "_config", want: false},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := apiValidationFieldNameIsClientFacing(tc.in); got != tc.want {
				t.Fatalf("apiValidationFieldNameIsClientFacing(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestAPIFieldContractViolationsUnit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		snippet       string
		wantViolation bool
	}{
		{name: "lower camel literal accepted", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{Field: "bookInstanceId", Message: "bad"} }`},
		{name: "lower snake query literal accepted", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{Field: "config_id", Message: "bad"} }`},
		{name: "dynamic helper accepted", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{Field: apiValidationField(field), Message: "bad"} }`},
		{name: "aliased services import rejected", snippet: `import svc "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &svc.ValidationError{Field: "BookInstanceID", Message: "bad"} }`, wantViolation: true},
		{name: "dot imported validation error rejected", snippet: `import . "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &ValidationError{Field: "BookInstanceID", Message: "bad"} }`, wantViolation: true},
		{name: "exported literal rejected", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{Field: "Title", Message: "bad"} }`, wantViolation: true},
		{name: "dynamic bypass rejected", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{Field: field, Message: "bad"} }`, wantViolation: true},
		{name: "invalid helper literal rejected", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{Field: apiValidationField("Title"), Message: "bad"} }`, wantViolation: true},
		{name: "unkeyed validation error rejected", snippet: `import services "github.com/Ambiguous-Interactive/lit-ledger/internal/services"` + "\n" + `func f(field string) { _ = &services.ValidationError{"Title", "bad", ""} }`, wantViolation: true},
		{name: "unrelated field literal ignored", snippet: `_ = struct{ Field string }{Field: "Title"}`},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			source := "package api\n" + tc.snippet
			if !strings.Contains(tc.snippet, "func ") {
				source = "package api\nfunc f(field string) {\n" + tc.snippet + "\n}"
			}
			file, err := parser.ParseFile(fset, "snippet.go", source, 0)
			if err != nil {
				t.Fatalf("ParseFile: %v", err)
			}
			violations := apiFieldContractViolations(fset, file)
			if got := len(violations) > 0; got != tc.wantViolation {
				t.Fatalf("violation = %v, want %v; violations=%v", got, tc.wantViolation, violations)
			}
		})
	}
}
