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
)

func TestLibraryTargetedUploadHandlersAuthorizeBeforeReadingUpload(t *testing.T) {
	t.Parallel()

	type uploadHandlerContract struct {
		sourceFile  string
		handler     string
		authCall    string
		requireOpen bool
	}
	contracts := []uploadHandlerContract{
		{sourceFile: "import_export.go", handler: "ImportCSV", authCall: "resolveImportTargetLibrary", requireOpen: true},
		{sourceFile: "import_export.go", handler: "ImportLibraryThing", authCall: "resolveImportTargetLibrary", requireOpen: true},
		{sourceFile: "import_export.go", handler: "ImportJSON", authCall: "resolveImportTargetLibrary", requireOpen: true},
		{sourceFile: "sources_handler.go", handler: "ImportConfig", authCall: "loadConnector", requireOpen: true},
	}

	var violations []string
	for _, contract := range contracts {
		fset, file := parseAPISource(t, contract.sourceFile)
		fn := requireAPIHandler(t, file, contract.sourceFile, contract.handler)
		authPos := firstCallPosition(fn, contract.authCall)
		if authPos == token.NoPos {
			violations = append(violations, fmt.Sprintf("%s: missing %s call", contract.handler, contract.authCall))
			continue
		}
		for _, access := range uploadBodyAccessPositions(fn) {
			if authPos >= access.pos {
				pos := fset.Position(access.pos)
				violations = append(violations, fmt.Sprintf("%s:%d: %s accesses upload body via %s before %s", pos.Filename, pos.Line, contract.handler, access.name, contract.authCall))
			}
		}
		if contract.requireOpen && len(selectorCallPositions(fn, "Open")) == 0 {
			violations = append(violations, fmt.Sprintf("%s: missing uploaded file Open call", contract.handler))
		}
	}

	for _, resolverContract := range []struct {
		sourceFile string
		resolver   string
	}{
		{sourceFile: "import_export.go", resolver: "resolveImportTargetLibrary"},
		{sourceFile: "sources_handler.go", resolver: "loadConnector"},
	} {
		fset, file := parseAPISource(t, resolverContract.sourceFile)
		resolver := requireAPIHandler(t, file, resolverContract.sourceFile, resolverContract.resolver)
		for _, access := range uploadBodyAccessPositions(resolver) {
			pos := fset.Position(access.pos)
			violations = append(violations, fmt.Sprintf("%s:%d: %s must not access upload body via %s; target auth must not parse request bodies", pos.Filename, pos.Line, resolverContract.resolver, access.name))
		}
	}

	fset, sourceFile := parseAPISource(t, "sources_handler.go")
	loadConnector := requireAPIHandler(t, sourceFile, "sources_handler.go", "loadConnector")
	authPos := firstCallPosition(loadConnector, "authorizeExistingLibraryResource")
	connectorPos := firstReceiverSelectorCallPosition(loadConnector, "registry", "Get")
	if authPos == token.NoPos {
		violations = append(violations, "loadConnector: missing authorizeExistingLibraryResource call")
	}
	if connectorPos == token.NoPos {
		violations = append(violations, "loadConnector: missing connector registry Get call")
	}
	if authPos != token.NoPos && connectorPos != token.NoPos && authPos >= connectorPos {
		pos := fset.Position(connectorPos)
		violations = append(violations, fmt.Sprintf("%s:%d: loadConnector must authorize the source config library before connector lookup", pos.Filename, pos.Line))
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("library-targeted upload authorization-order violations:\n%s", strings.Join(violations, "\n"))
	}
}

type uploadBodyAccess struct {
	name string
	pos  token.Pos
}

func uploadBodyAccessPositions(fn *ast.FuncDecl) []uploadBodyAccess {
	bodyReadCalls := []string{
		"FormFile",
		"FormValue",
		"FormParams",
		"GetBody",
		"MultipartForm",
		"MultipartReader",
		"Open",
		"ParseMultipartForm",
		"Read",
		"ReadAll",
	}
	var accesses []uploadBodyAccess
	for _, name := range bodyReadCalls {
		for _, pos := range selectorCallPositions(fn, name) {
			accesses = append(accesses, uploadBodyAccess{name: name, pos: pos})
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == "Body" {
			accesses = append(accesses, uploadBodyAccess{name: "Body", pos: sel.Pos()})
		}
		return true
	})
	return accesses
}

func TestImportExportLibraryScopedReadsUsePrincipalScopedServices(t *testing.T) {
	t.Parallel()

	fset, file := parseAPISource(t, "import_export.go")
	expected := map[string]string{
		"ListHistory":   "ListImportHistoryForPrincipal",
		"GetHistory":    "GetImportHistoryForPrincipal",
		"DeleteHistory": "DeleteImportHistoryForPrincipal",
		"ExportJSON":    "ExportJSONForPrincipal",
		"ExportCSV":     "ExportCSVForPrincipal",
	}

	var violations []string
	for handler, scopedMethod := range expected {
		fn := requireAPIHandler(t, file, "import_export.go", handler)
		principalPos := firstCallPosition(fn, "requireAuthenticatedPrincipal")
		scopedPos := firstCallPosition(fn, scopedMethod)
		if principalPos == token.NoPos {
			pos := fset.Position(fn.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d: %s must call requireAuthenticatedPrincipal before library-scoped reads/exports", pos.Filename, pos.Line, handler))
		}
		if scopedPos == token.NoPos {
			pos := fset.Position(fn.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d: %s must call %s", pos.Filename, pos.Line, handler, scopedMethod))
		}
		if principalPos != token.NoPos && scopedPos != token.NoPos && principalPos >= scopedPos {
			pos := fset.Position(scopedPos)
			violations = append(violations, fmt.Sprintf("%s:%d: %s must authenticate principal before calling %s", pos.Filename, pos.Line, handler, scopedMethod))
		}
		for _, unscoped := range []string{"ListImportHistory", "GetImportHistory", "DeleteImportHistory", "ExportJSON", "ExportCSV"} {
			if unscoped == scopedMethod {
				continue
			}
			if pos := firstCallPosition(fn, unscoped); pos != token.NoPos {
				position := fset.Position(pos)
				violations = append(violations, fmt.Sprintf("%s:%d: %s calls unscoped %s; use %s", position.Filename, position.Line, handler, unscoped, scopedMethod))
			}
		}
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("import/export library-scoped handler violations:\n%s", strings.Join(violations, "\n"))
	}
}

func parseAPISource(t *testing.T, sourceFile string) (*token.FileSet, *ast.File) {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	path := filepath.Join(filepath.Dir(thisFile), sourceFile)
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}
	return fset, file
}

func requireAPIHandler(t *testing.T, file *ast.File, sourceFile, name string) *ast.FuncDecl {
	t.Helper()

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == name && fn.Body != nil {
			return fn
		}
	}
	t.Fatalf("handler %s not found in %s", name, sourceFile)
	return nil
}

func firstCallPosition(fn *ast.FuncDecl, name string) token.Pos {
	first := token.NoPos
	for _, pos := range selectorCallPositions(fn, name) {
		if first == token.NoPos || pos < first {
			first = pos
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if ok && ident.Name == name && (first == token.NoPos || call.Pos() < first) {
			first = call.Pos()
		}
		return true
	})
	return first
}

func firstReceiverSelectorCallPosition(fn *ast.FuncDecl, receiverSelector, method string) token.Pos {
	first := token.NoPos
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != method {
			return true
		}
		receiver, ok := sel.X.(*ast.SelectorExpr)
		if ok && receiver.Sel.Name == receiverSelector && (first == token.NoPos || call.Pos() < first) {
			first = call.Pos()
		}
		return true
	})
	return first
}

func selectorCallPositions(fn *ast.FuncDecl, name string) []token.Pos {
	var positions []token.Pos
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if ok && sel.Sel.Name == name {
			positions = append(positions, call.Pos())
		}
		return true
	})
	return positions
}
