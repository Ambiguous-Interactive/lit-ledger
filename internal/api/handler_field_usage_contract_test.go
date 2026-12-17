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

type handlerFieldUsage struct {
	handler string
	field   string
	pos     token.Position
	read    bool
}

// TestAPIHandlerFieldsAreRead catches stale constructor dependencies that are
// stored on handlers but never used by request handling code.
func TestAPIHandlerFieldsAreRead(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	dir := filepath.Dir(thisFile)
	fset := token.NewFileSet()
	fields := map[string]*handlerFieldUsage{}
	var violations []string
	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})

	for _, sourcePath := range files {
		file, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", sourcePath, err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				typeSpec, ok := spec.(*ast.TypeSpec)
				if !ok || !strings.HasSuffix(typeSpec.Name.Name, "Handler") {
					continue
				}
				structType, ok := typeSpec.Type.(*ast.StructType)
				if !ok || structType.Fields == nil {
					continue
				}
				for _, field := range structType.Fields.List {
					if len(field.Names) == 0 {
						pos := fset.Position(field.Type.Pos())
						violations = append(violations, fmt.Sprintf(
							"%s:%d: %s embeds an anonymous field; handler dependencies must be named so stale fields are contract-checked",
							filepath.ToSlash(pos.Filename),
							pos.Line,
							typeSpec.Name.Name,
						))
						continue
					}
					for _, name := range field.Names {
						if name.Name == "_" || ast.IsExported(name.Name) {
							continue
						}
						key := handlerFieldKey(typeSpec.Name.Name, name.Name)
						fields[key] = &handlerFieldUsage{
							handler: typeSpec.Name.Name,
							field:   name.Name,
							pos:     fset.Position(name.Pos()),
						}
					}
				}
			}
		}
	}

	for _, sourcePath := range files {
		file, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", sourcePath, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			receiverName, handlerName, ok := handlerMethodReceiver(fn)
			if !ok {
				continue
			}
			assigned := map[*ast.SelectorExpr]struct{}{}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				assign, ok := node.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for _, lhs := range assign.Lhs {
					if selector, ok := lhs.(*ast.SelectorExpr); ok {
						assigned[selector] = struct{}{}
					}
				}
				return true
			})
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				selector, ok := node.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if _, isAssigned := assigned[selector]; isAssigned {
					return true
				}
				receiver, ok := selector.X.(*ast.Ident)
				if !ok || receiver.Name != receiverName {
					return true
				}
				if field, ok := fields[handlerFieldKey(handlerName, selector.Sel.Name)]; ok {
					field.read = true
				}
				return true
			})
		}
	}

	for _, field := range fields {
		if field.read {
			continue
		}
		violations = append(violations, fmt.Sprintf(
			"%s:%d: %s.%s is stored but never read",
			filepath.ToSlash(field.pos.Filename),
			field.pos.Line,
			field.handler,
			field.field,
		))
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"API handler field usage contract violations:\n%s\n\nFix: remove stale fields/dependencies, or read the dependency in request handling code.",
			strings.Join(violations, "\n"),
		)
	}
}

func handlerFieldKey(handlerName, fieldName string) string {
	return handlerName + "." + fieldName
}

func handlerMethodReceiver(fn *ast.FuncDecl) (string, string, bool) {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return "", "", false
	}
	recv := fn.Recv.List[0]
	if len(recv.Names) != 1 {
		return "", "", false
	}
	handlerName := ""
	switch typ := recv.Type.(type) {
	case *ast.StarExpr:
		if ident, ok := typ.X.(*ast.Ident); ok {
			handlerName = ident.Name
		}
	case *ast.Ident:
		handlerName = typ.Name
	}
	if !strings.HasSuffix(handlerName, "Handler") {
		return "", "", false
	}
	return recv.Names[0].Name, handlerName, true
}
