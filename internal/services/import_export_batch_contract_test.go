package services

import (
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

func TestImportExportUsesBatchRepositoryReads(t *testing.T) {
	t.Parallel()

	functions, fset := parseImportServiceFunctions(t)
	required := map[string][]string{
		"exportJSON":           {"exportBooks"},
		"exportBooks":          {"GetBookAuthorsByBookIDs", "GetBookTagsByBookIDs", "GetBookCategoriesByBookIDs", "GetIdentifiersByBookIDs"},
		"exportAuthorsByID":    {"ListByIDs"},
		"exportTagsByID":       {"ListByIDs"},
		"exportCategoriesByID": {"ListByIDs"},
		"exportCSV":            {"exportBooks", "exportAuthorsByID", "exportTagsByID", "exportCategoriesByID"},
	}
	forbidden := map[string][]string{
		"exportJSON":           {"exportBook", "GetBookAuthors", "GetBookTags", "GetBookCategories", "GetIdentifiersByBookID", "GetByID"},
		"exportBooks":          {"GetBookAuthors", "GetBookTags", "GetBookCategories", "GetIdentifiersByBookID", "GetByID"},
		"exportAuthorsByID":    {"GetByID"},
		"exportTagsByID":       {"GetByID"},
		"exportCategoriesByID": {"GetByID"},
		"exportCSV":            {"exportBook", "GetBookAuthors", "GetBookTags", "GetBookCategories", "GetIdentifiersByBookID", "GetByID"},
	}

	var violations []string
	if _, ok := functions["exportBook"]; ok {
		violations = append(violations, "exportBook helper must not be reintroduced; exportBooks is the single hydration path")
	}
	for fnName, calls := range required {
		fn := requireImportServiceFunction(t, functions, fnName)
		callCounts := importExportCallCounts(fn)
		for _, call := range calls {
			if callCounts[call] == 0 {
				violations = append(violations, positionString(fset, fn.Name.Pos())+": "+fnName+" must call "+call)
			}
		}
	}
	for fnName, calls := range forbidden {
		fn := requireImportServiceFunction(t, functions, fnName)
		callCounts := importExportCallCounts(fn)
		for _, call := range calls {
			if callCounts[call] > 0 {
				violations = append(violations, positionString(fset, fn.Name.Pos())+": "+fnName+" must not call "+call)
			}
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("import/export batch-read contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestCSVImportCachesCategoryLookups(t *testing.T) {
	t.Parallel()

	functions, fset := parseImportServiceFunctions(t)
	var violations []string

	importFn := requireImportServiceFunction(t, functions, "ImportCSVToLibrary")
	if !functionDeclaresMakeMap(importFn, "categoryCache") {
		violations = append(violations, positionString(fset, importFn.Name.Pos())+": ImportCSVToLibrary must allocate a categoryCache map")
	}
	if !functionCallsWithIdentArg(importFn, "importCSVRow", "categoryCache") {
		violations = append(violations, positionString(fset, importFn.Name.Pos())+": ImportCSVToLibrary must pass categoryCache to importCSVRow")
	}

	rowFn := requireImportServiceFunction(t, functions, "importCSVRow")
	if !functionHasParam(rowFn, "categoryCache") {
		violations = append(violations, positionString(fset, rowFn.Name.Pos())+": importCSVRow must accept categoryCache")
	}
	if !functionCallsWithIdentArg(rowFn, "findOrCreateCategory", "categoryCache") {
		violations = append(violations, positionString(fset, rowFn.Name.Pos())+": importCSVRow must pass categoryCache to findOrCreateCategory")
	}

	categoryFn := requireImportServiceFunction(t, functions, "findOrCreateCategory")
	if !functionHasParam(categoryFn, "cache") {
		violations = append(violations, positionString(fset, categoryFn.Name.Pos())+": findOrCreateCategory must accept a cache map")
	}
	cacheRead := firstMapReadPos(categoryFn, "cache")
	getBySlug := firstCallPos(categoryFn, "GetBySlug")
	if !cacheRead.IsValid() {
		violations = append(violations, positionString(fset, categoryFn.Name.Pos())+": findOrCreateCategory must read cache before category lookup")
	} else if getBySlug.IsValid() && cacheRead > getBySlug {
		violations = append(violations, positionString(fset, cacheRead)+": findOrCreateCategory cache read must happen before GetBySlug")
	}
	if assignments := countMapAssignments(categoryFn, "cache"); assignments < 2 {
		violations = append(violations, positionString(fset, categoryFn.Name.Pos())+": findOrCreateCategory must populate cache on lookup and create paths")
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("CSV import category cache contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

func parseImportServiceFunctions(t *testing.T) (map[string]*ast.FuncDecl, *token.FileSet) {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)
	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})
	fset := token.NewFileSet()
	functions := make(map[string]*ast.FuncDecl)
	foundImportService := false
	for _, sourcePath := range files {
		if filepath.Base(sourcePath) == "import_service.go" {
			foundImportService = true
			file, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("ParseFile(%q): %v", sourcePath, err)
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name == nil || fn.Body == nil {
					continue
				}
				functions[fn.Name.Name] = fn
			}
		}
	}
	if !foundImportService {
		t.Fatal("import_service.go not found; cannot enforce import/export batch-read contract")
	}
	return functions, fset
}

func requireImportServiceFunction(t *testing.T, functions map[string]*ast.FuncDecl, name string) *ast.FuncDecl {
	t.Helper()

	fn, ok := functions[name]
	if !ok {
		t.Fatalf("import service function %s not found; cannot enforce batch-read contract", name)
	}
	return fn
}

func importExportCallCounts(fn *ast.FuncDecl) map[string]int {
	calls := make(map[string]int)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			calls[fun.Name]++
		case *ast.SelectorExpr:
			calls[fun.Sel.Name]++
		}
		return true
	})
	return calls
}

func functionHasParam(fn *ast.FuncDecl, name string) bool {
	if fn.Type == nil || fn.Type.Params == nil {
		return false
	}
	for _, field := range fn.Type.Params.List {
		for _, paramName := range field.Names {
			if paramName.Name == name {
				return true
			}
		}
	}
	return false
}

func functionDeclaresMakeMap(fn *ast.FuncDecl, name string) bool {
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range stmt.Lhs {
				if i >= len(stmt.Rhs) || identName(lhs) != name {
					continue
				}
				if makeCallCreatesMap(stmt.Rhs[i]) {
					found = true
					return false
				}
			}
		case *ast.ValueSpec:
			for i, ident := range stmt.Names {
				if ident.Name != name || i >= len(stmt.Values) {
					continue
				}
				if makeCallCreatesMap(stmt.Values[i]) {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

func functionCallsWithIdentArg(fn *ast.FuncDecl, callName, argName string) bool {
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || calledName(call.Fun) != callName {
			return true
		}
		for _, arg := range call.Args {
			if identName(arg) == argName {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func firstMapReadPos(fn *ast.FuncDecl, mapName string) token.Pos {
	assignmentPositions := make(map[token.Pos]struct{})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range assign.Lhs {
			index, ok := lhs.(*ast.IndexExpr)
			if ok && identName(index.X) == mapName {
				assignmentPositions[index.Pos()] = struct{}{}
			}
		}
		return true
	})

	var first token.Pos
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		index, ok := n.(*ast.IndexExpr)
		if !ok || identName(index.X) != mapName {
			return true
		}
		if _, isAssignment := assignmentPositions[index.Pos()]; isAssignment {
			return true
		}
		if !first.IsValid() || index.Pos() < first {
			first = index.Pos()
		}
		return true
	})
	return first
}

func firstCallPos(fn *ast.FuncDecl, name string) token.Pos {
	var first token.Pos
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || calledName(call.Fun) != name {
			return true
		}
		if !first.IsValid() || call.Pos() < first {
			first = call.Pos()
		}
		return true
	})
	return first
}

func countMapAssignments(fn *ast.FuncDecl, mapName string) int {
	assignments := 0
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range assign.Lhs {
			index, ok := lhs.(*ast.IndexExpr)
			if ok && identName(index.X) == mapName {
				assignments++
			}
		}
		return true
	})
	return assignments
}

func makeCallCreatesMap(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || calledName(call.Fun) != "make" || len(call.Args) == 0 {
		return false
	}
	_, ok = call.Args[0].(*ast.MapType)
	return ok
}

func calledName(expr ast.Expr) string {
	switch fun := expr.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		return fun.Sel.Name
	default:
		return ""
	}
}

func identName(expr ast.Expr) string {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return ""
	}
	return ident.Name
}
