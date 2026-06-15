package notifications

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWebPushNotificationModelFanoutUsesAudienceScopedRepository(t *testing.T) {
	t.Parallel()

	assertNotificationModelFanoutUsesAudienceScopedRepository(t, "webpush.go", "WebPushService", "subRepo", "ListPushEnabledForNotification")
}

func TestSNSNotificationModelFanoutUsesAudienceScopedRepository(t *testing.T) {
	t.Parallel()

	assertNotificationModelFanoutUsesAudienceScopedRepository(t, "sns.go", "SNSService", "deviceRepo", "ListPushEnabledForNotification")
}

func assertNotificationModelFanoutUsesAudienceScopedRepository(t *testing.T, sourceFile, receiverType, repoField, scopedMethod string) {
	t.Helper()

	fileAST, fset := parseNotificationSourceFile(t, sourceFile)
	fn := findNotificationMethod(fileAST, receiverType, "SendNotificationFromModel")
	if fn == nil {
		t.Fatalf("%s.SendNotificationFromModel not found in %s", receiverType, sourceFile)
	}

	var foundScoped bool
	var broadCalls []token.Position
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if recv, ok := sel.X.(*ast.Ident); ok && recv.Name == "s" && sel.Sel.Name == "SendNotification" {
			broadCalls = append(broadCalls, fset.Position(sel.Sel.Pos()))
			return true
		}
		recv, ok := sel.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := recv.X.(*ast.Ident)
		if !ok || base.Name != "s" || recv.Sel.Name != repoField {
			return true
		}
		switch sel.Sel.Name {
		case scopedMethod:
			foundScoped = true
		case "ListPushEnabled":
			broadCalls = append(broadCalls, fset.Position(sel.Sel.Pos()))
		}
		return true
	})

	if len(broadCalls) > 0 {
		t.Fatalf("%s.SendNotificationFromModel must not use broad fan-out calls: %v", receiverType, broadCalls)
	}
	if !foundScoped {
		t.Fatalf("%s.SendNotificationFromModel must call s.%s.%s", receiverType, repoField, scopedMethod)
	}
}

func parseNotificationSourceFile(t *testing.T, sourceFile string) (*ast.File, *token.FileSet) {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	sourcePath := filepath.Join(filepath.Dir(filename), sourceFile)
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", sourcePath, err)
	}
	return fileAST, fset
}

func findNotificationMethod(fileAST *ast.File, receiverType, methodName string) *ast.FuncDecl {
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != methodName || fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}
		star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		ident, ok := star.X.(*ast.Ident)
		if ok && ident.Name == receiverType {
			return fn
		}
	}
	return nil
}
