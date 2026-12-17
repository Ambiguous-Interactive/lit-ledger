package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOIDCCallbackConsumesStateBeforeProviderExchange(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	sourcePath := filepath.Join(filepath.Dir(thisFile), "auth_service.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourcePath, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q) returned error: %v", sourcePath, err)
	}

	fn := findFunction(file, "CompleteOIDCCallback")
	if fn == nil || fn.Body == nil {
		t.Fatal("CompleteOIDCCallback function not found")
	}

	var consumePos token.Pos
	var exchangePos token.Pos
	var getPos token.Pos
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok || selector.Sel == nil {
			return true
		}
		switch selector.Sel.Name {
		case "ConsumeWithNativeHandoffVerifierHash":
			if consumePos == token.NoPos || selector.Sel.Pos() < consumePos {
				consumePos = selector.Sel.Pos()
			}
		case "Exchange":
			if exchangePos == token.NoPos || selector.Sel.Pos() < exchangePos {
				exchangePos = selector.Sel.Pos()
			}
		case "GetWithNativeHandoffVerifierHash":
			getPos = selector.Sel.Pos()
		}
		return true
	})

	if getPos != token.NoPos {
		t.Fatalf("CompleteOIDCCallback must not read OIDC state verifier material without consuming it; found GetWithNativeHandoffVerifierHash at %s", fset.Position(getPos))
	}
	if consumePos == token.NoPos {
		t.Fatal("CompleteOIDCCallback must consume OIDC state with ConsumeWithNativeHandoffVerifierHash")
	}
	if exchangePos == token.NoPos {
		t.Fatal("CompleteOIDCCallback provider Exchange call not found")
	}
	if !consumePos.IsValid() || !exchangePos.IsValid() || consumePos > exchangePos {
		t.Fatalf("CompleteOIDCCallback must consume OIDC state before provider Exchange; consume=%s exchange=%s",
			fset.Position(consumePos), fset.Position(exchangePos))
	}
}

func findFunction(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name != nil && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}
