package db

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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestDBTestSourceHygieneContracts prevents small test-maintenance escapes
// that compile cleanly but leave confusing cleanup patterns behind.
func TestDBTestSourceHygieneContracts(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dbRoot := filepath.Dir(thisFile)

	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{IncludeTests: true})
	packageStringConstants := dbTestPackageStringConstants(t, files)

	var violations []string
	for _, path := range files {
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		violations = append(violations, dbTestSourceHygieneViolations(t, path, packageStringConstants)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"DB test source hygiene violations:\n%s\n\nFix: use wildcard constants directly instead of appending another %% wildcard, and remove dead imports/helpers instead of keeping imports alive with blank-identifier function literals.",
			strings.Join(violations, "\n"),
		)
	}
}

func dbTestSourceHygieneViolations(t *testing.T, path string, packageStringConstants map[string]string) []string {
	t.Helper()

	return dbTestSourceHygieneViolationsFromSource(t, path, nil, packageStringConstants)
}

func dbTestSourceHygieneViolationsFromSource(
	t *testing.T,
	path string,
	src any,
	packageStringConstants map[string]string,
) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	stringConstants := dbTestStringConstants(fileAST, packageStringConstants)
	var violations []string
	ast.Inspect(fileAST, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.BinaryExpr:
			if dbTestDoubleWildcardAppend(node, stringConstants) {
				pos := fset.Position(node.Pos())
				violations = append(violations, pos.String()+": string constant that already ends with % is appended with another %")
			}
		case *ast.ValueSpec:
			if dbTestBlankFuncLiteralValue(node) {
				pos := fset.Position(node.Pos())
				violations = append(violations, pos.String()+": blank-identifier function literal keeps otherwise-unused code/imports alive")
			}
		}
		return true
	})
	return violations
}

func dbTestPackageStringConstants(t *testing.T, files []string) map[string]string {
	t.Helper()

	var asts []*ast.File
	for _, path := range files {
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		asts = append(asts, fileAST)
	}

	values := map[string]string{}
	for {
		before := len(values)
		for _, fileAST := range asts {
			values = dbTestStringConstants(fileAST, values)
		}
		if len(values) == before {
			return values
		}
	}
}

func dbTestStringConstants(fileAST *ast.File, seed map[string]string) map[string]string {
	values := map[string]string{}
	for name, value := range seed {
		values[name] = value
	}
	for _, decl := range fileAST.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		var previousValues []ast.Expr
		for _, specNode := range gen.Specs {
			spec, ok := specNode.(*ast.ValueSpec)
			if !ok {
				continue
			}
			specValues := spec.Values
			if len(specValues) == 0 {
				specValues = previousValues
			} else {
				previousValues = spec.Values
			}
			for i, name := range spec.Names {
				if name.Name == "_" || i >= len(specValues) {
					continue
				}
				if value, ok := dbTestConstStringValue(specValues[i], values); ok {
					values[name.Name] = value
				}
			}
		}
	}
	return values
}

func dbTestConstStringValue(expr ast.Expr, constants map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(e.Value)
		return value, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, ok := dbTestConstStringValue(e.X, constants)
		if !ok {
			return "", false
		}
		right, ok := dbTestConstStringValue(e.Y, constants)
		if !ok {
			return "", false
		}
		return left + right, true
	case *ast.Ident:
		value, ok := constants[e.Name]
		return value, ok
	default:
		return "", false
	}
}

func dbTestDoubleWildcardAppend(binary *ast.BinaryExpr, constants map[string]string) bool {
	if binary.Op != token.ADD {
		return false
	}
	left, ok := dbTestConstStringValue(binary.X, constants)
	if !ok || !strings.HasSuffix(left, "%") {
		return false
	}
	right, ok := dbTestConstStringValue(binary.Y, constants)
	return ok && right == "%"
}

func dbTestBlankFuncLiteralValue(spec *ast.ValueSpec) bool {
	for i, name := range spec.Names {
		if name.Name != "_" || i >= len(spec.Values) {
			continue
		}
		if _, ok := spec.Values[i].(*ast.FuncLit); ok {
			return true
		}
	}
	return false
}

func TestDBTestSourceHygieneContractDetectorSmoke(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "double wildcard",
			src: `package db
const prefix = "Contract "
const pattern = prefix + "%"
func cleanup() string { return pattern + "%" }`,
			want: 1,
		},
		{
			name: "omitted const value double wildcard",
			src: `package db
const (
	pattern = "Contract %"
	alias
)
func cleanup() string { return alias + "%" }`,
			want: 1,
		},
		{
			name: "single wildcard",
			src: `package db
const prefix = "Contract "
func cleanup() string { return prefix + "%" }`,
			want: 0,
		},
		{
			name: "package constant double wildcard",
			src: `package db
func cleanup() string { return packagePattern + "%" }`,
			want: 1,
		},
		{
			name: "blank func literal",
			src: `package db
var _ = func() {}`,
			want: 1,
		},
		{
			name: "interface assertion",
			src: `package db
type iface interface{ m() }
type impl struct{}
func (*impl) m() {}
var _ iface = (*impl)(nil)`,
			want: 0,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			packageConstants := map[string]string{"packagePattern": "Contract %"}
			got := dbTestSourceHygieneViolationsFromSource(t, "snippet_test.go", tc.src, packageConstants)
			if len(got) != tc.want {
				t.Fatalf("violations len = %d, want %d: %v", len(got), tc.want, got)
			}
		})
	}
}
