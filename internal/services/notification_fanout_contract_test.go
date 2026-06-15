package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNotificationCreateUsesAudienceScopedPushFanout(t *testing.T) {
	t.Parallel()

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	sourcePath := filepath.Join(filepath.Dir(filename), "notification_service.go")
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", sourcePath, err)
	}

	createFn := findNotificationServiceCreate(fileAST)
	if createFn == nil {
		t.Fatal("NotificationService.Create not found")
	}

	cloneVars := notificationFanoutCloneVars(createFn)
	var foundWebPushModel, foundSNSModel bool
	var broadCalls []token.Position
	var unsafeArgs []token.Position
	ast.Inspect(createFn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		recv, ok := sel.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		base, ok := recv.X.(*ast.Ident)
		if !ok || base.Name != "s" {
			return true
		}
		switch recv.Sel.Name {
		case "webPush":
			switch sel.Sel.Name {
			case "SendNotificationFromModel":
				foundWebPushModel = true
				if !notificationFanoutCallUsesClone(call, cloneVars) {
					unsafeArgs = append(unsafeArgs, fset.Position(sel.Sel.Pos()))
				}
			case "SendNotification":
				broadCalls = append(broadCalls, fset.Position(sel.Sel.Pos()))
			}
		case "snsPush":
			switch sel.Sel.Name {
			case "SendNotificationFromModel":
				foundSNSModel = true
				if !notificationFanoutCallUsesClone(call, cloneVars) {
					unsafeArgs = append(unsafeArgs, fset.Position(sel.Sel.Pos()))
				}
			case "SendNotification":
				broadCalls = append(broadCalls, fset.Position(sel.Sel.Pos()))
			}
		}
		return true
	})

	if len(broadCalls) > 0 {
		t.Fatalf("NotificationService.Create must not use broad push/SNS SendNotification calls; got %v", broadCalls)
	}
	if len(unsafeArgs) > 0 {
		t.Fatalf("NotificationService.Create must pass cloneNotificationForFanout snapshots into async push/SNS sends; unsafe calls at %v", unsafeArgs)
	}
	if !foundWebPushModel {
		t.Fatal("NotificationService.Create must call s.webPush.SendNotificationFromModel so Web Push uses notification audience filters")
	}
	if !foundSNSModel {
		t.Fatal("NotificationService.Create must call s.snsPush.SendNotificationFromModel so SNS uses notification audience filters")
	}
}

func notificationFanoutCloneVars(fn *ast.FuncDecl) map[string]struct{} {
	out := map[string]struct{}{}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for i, rhs := range assign.Rhs {
			call, ok := rhs.(*ast.CallExpr)
			if !ok {
				continue
			}
			fun, ok := call.Fun.(*ast.Ident)
			if !ok || fun.Name != "cloneNotificationForFanout" || len(call.Args) != 1 {
				continue
			}
			arg, ok := call.Args[0].(*ast.Ident)
			if !ok || arg.Name != "notification" {
				continue
			}
			ident, ok := assign.Lhs[i].(*ast.Ident)
			if ok {
				out[ident.Name] = struct{}{}
			}
		}
		return true
	})
	return out
}

func notificationFanoutCallUsesClone(call *ast.CallExpr, cloneVars map[string]struct{}) bool {
	if len(call.Args) != 2 {
		return false
	}
	ident, ok := call.Args[1].(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = cloneVars[ident.Name]
	return ok
}

func findNotificationServiceCreate(fileAST *ast.File) *ast.FuncDecl {
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "Create" || fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}
		star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		ident, ok := star.X.(*ast.Ident)
		if ok && ident.Name == "NotificationService" {
			return fn
		}
	}
	return nil
}
