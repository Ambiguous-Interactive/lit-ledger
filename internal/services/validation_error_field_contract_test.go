package services

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestServicesValidationErrorFieldIsClientFacingLowerCamel prevents service
// validators from returning Go model field names like "Title" or
// "BookInstanceID" through API error envelopes. Service-layer validation
// errors are client-visible when handlers pass them to handleError, so Field
// literals should name lower-camel request fields, dotted lower-camel paths, or
// route/form/query parameter names.
func TestServicesValidationErrorFieldIsClientFacingLowerCamel(t *testing.T) {
	t.Parallel()

	fset, files := parseServicesPackageNonTestFiles(t, ".")

	var violations []servicesFieldContractViolation
	for _, file := range files {
		violations = append(violations, servicesFieldContractViolations(fset, file)...)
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
	t.Fatalf("services Field literals must be client-facing lower-camel names:\n%s", strings.Join(msgs, "\n"))
}

type servicesFieldContractViolation struct {
	Pos  token.Position
	Line string
}

func servicesFieldContractViolations(fset *token.FileSet, file *ast.File) []servicesFieldContractViolation {
	var out []servicesFieldContractViolation
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if !isServicesValidationErrorComposite(lit) {
			return true
		}
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				pos := fset.Position(elt.Pos())
				out = append(out, servicesFieldContractViolation{
					Pos:  pos,
					Line: fmt.Sprintf("%s:%d: ValidationError literals must use keyed fields so Field can be audited", pos.Filename, pos.Line),
				})
				continue
			}
			keyIdent, ok := kv.Key.(*ast.Ident)
			if !ok || keyIdent.Name != "Field" {
				continue
			}
			if violation, bad := validationFieldExprViolation(fset, kv.Value); bad {
				out = append(out, violation)
				continue
			}
		}
		return true
	})
	return out
}

func isServicesValidationErrorComposite(lit *ast.CompositeLit) bool {
	ident, ok := lit.Type.(*ast.Ident)
	return ok && ident.Name == "ValidationError"
}

func validationFieldExprViolation(fset *token.FileSet, expr ast.Expr) (servicesFieldContractViolation, bool) {
	fieldLit, ok := expr.(*ast.BasicLit)
	if ok && fieldLit.Kind == token.STRING {
		return validationFieldLiteralViolation(fset, fieldLit)
	}

	call, ok := expr.(*ast.CallExpr)
	if !ok {
		pos := fset.Position(expr.Pos())
		return servicesFieldContractViolation{
			Pos:  pos,
			Line: fmt.Sprintf("%s:%d: dynamic Field expressions must go through clientValidationField(...)", pos.Filename, pos.Line),
		}, true
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "clientValidationField" {
		pos := fset.Position(expr.Pos())
		return servicesFieldContractViolation{
			Pos:  pos,
			Line: fmt.Sprintf("%s:%d: dynamic Field expressions must go through clientValidationField(...)", pos.Filename, pos.Line),
		}, true
	}
	if len(call.Args) == 1 {
		if fieldLit, ok := call.Args[0].(*ast.BasicLit); ok && fieldLit.Kind == token.STRING {
			return validationFieldLiteralViolation(fset, fieldLit)
		}
	}
	return servicesFieldContractViolation{}, false
}

func validationFieldLiteralViolation(fset *token.FileSet, fieldLit *ast.BasicLit) (servicesFieldContractViolation, bool) {
	fieldName, err := strconv.Unquote(fieldLit.Value)
	if err != nil {
		pos := fset.Position(fieldLit.Pos())
		return servicesFieldContractViolation{
			Pos:  pos,
			Line: fmt.Sprintf("%s:%d: Field literal could not be parsed: %v", pos.Filename, pos.Line, err),
		}, true
	}
	if validationFieldNameIsClientFacing(fieldName) {
		return servicesFieldContractViolation{}, false
	}
	pos := fset.Position(fieldLit.Pos())
	return servicesFieldContractViolation{
		Pos:  pos,
		Line: fmt.Sprintf("%s:%d: Field %q must be lower-camel or dotted lower-camel", pos.Filename, pos.Line, fieldName),
	}, true
}

func TestValidationFieldNameIsClientFacing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "lower camel", in: "bookInstanceId", want: true},
		{name: "dotted lower camel", in: "filter.bookIds", want: true},
		{name: "single lowercase", in: "x", want: true},
		{name: "empty", in: "", want: false},
		{name: "empty segment", in: "filter.", want: false},
		{name: "exported field", in: "Title", want: false},
		{name: "initialism model field", in: "BookInstanceID", want: false},
		{name: "snake case", in: "book_instance_id", want: false},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := validationFieldNameIsClientFacing(tc.in); got != tc.want {
				t.Fatalf("validationFieldNameIsClientFacing(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestServicesFieldContractViolationsUnit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		snippet       string
		wantViolation bool
	}{
		{name: "lower camel literal accepted", snippet: `_ = &ValidationError{Field: "bookInstanceId", Message: "bad"}`},
		{name: "dotted lower camel literal accepted", snippet: `_ = &ValidationError{Field: "filter.bookIds", Message: "bad"}`},
		{name: "dynamic helper accepted", snippet: `_ = &ValidationError{Field: clientValidationField(field), Message: "bad"}`},
		{name: "exported literal rejected", snippet: `_ = &ValidationError{Field: "Title", Message: "bad"}`, wantViolation: true},
		{name: "initialism model field rejected", snippet: `_ = &ValidationError{Field: "BookInstanceID", Message: "bad"}`, wantViolation: true},
		{name: "empty segment rejected", snippet: `_ = &ValidationError{Field: "filter.", Message: "bad"}`, wantViolation: true},
		{name: "dynamic bypass rejected", snippet: `_ = &ValidationError{Field: field, Message: "bad"}`, wantViolation: true},
		{name: "invalid helper literal rejected", snippet: `_ = &ValidationError{Field: clientValidationField("Title"), Message: "bad"}`, wantViolation: true},
		{name: "unkeyed validation error rejected", snippet: `_ = &ValidationError{"BookInstanceID", "bad", ""}`, wantViolation: true},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "snippet.go", "package services\nfunc f(field string) {\n"+tc.snippet+"\n}", 0)
			if err != nil {
				t.Fatalf("ParseFile: %v", err)
			}
			violations := servicesFieldContractViolations(fset, file)
			if got := len(violations) > 0; got != tc.wantViolation {
				t.Fatalf("violation = %v, want %v; violations=%v", got, tc.wantViolation, violations)
			}
		})
	}
}
