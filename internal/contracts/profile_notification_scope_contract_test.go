package contracts

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestProfileServiceDependencyAndAtomicUpdateContract(t *testing.T) {
	t.Parallel()

	file := parseRepoGoFile(t, "internal/services/profile_service.go")
	profileStruct := requireTypeStruct(t, file, "ProfileService")
	for _, field := range profileStruct.Fields.List {
		for _, name := range field.Names {
			if name.Name == "sessionRepo" {
				t.Fatalf("ProfileService has dead sessionRepo dependency; session revocation belongs in UserRepository.DeactivateAndRevokeSessionsGuardingLastActiveAdmin")
			}
		}
	}

	updateProfile := requireMethod(t, file, "ProfileService", "UpdateProfile")
	if !methodCallsSelector(updateProfile, "userRepo", "UpdateProfileAndPreferences") {
		t.Fatalf("ProfileService.UpdateProfile must use UserRepository.UpdateProfileAndPreferences for combined display-name/preference writes")
	}
}

func TestNotificationPublicDeleteIsUserScopedContract(t *testing.T) {
	t.Parallel()

	apiFile := parseRepoGoFile(t, "internal/api/notifications.go")
	apiDelete := requireMethod(t, apiFile, "NotificationHandler", "Delete")
	if !functionCalls(apiDelete, "requireAuthenticatedPrincipal") {
		t.Fatalf("NotificationHandler.Delete must authenticate the caller before deleting/hiding notifications")
	}
	// Phase 6: public delete is principal-aware (library-scoped). The handler
	// must delegate through the principal-aware service method so the per-user
	// hide is membership-scoped, never a global purge.
	if !methodCallsSelector(apiDelete, "svc", "DeleteForPrincipal") {
		t.Fatalf("NotificationHandler.Delete must delegate through NotificationService.DeleteForPrincipal with the authenticated principal")
	}

	serviceFile := parseRepoGoFile(t, "internal/services/notification_service.go")
	serviceDelete := requireMethod(t, serviceFile, "NotificationService", "DeleteForPrincipal")
	if !methodCallsSelector(serviceDelete, "repo", "HideForUser") {
		t.Fatalf("NotificationService.DeleteForPrincipal must call NotificationRepository.HideForUser, not a global notification delete")
	}
	if methodCallsSelector(serviceDelete, "repo", "DeleteGlobal") {
		t.Fatalf("NotificationService.DeleteForPrincipal calls DeleteGlobal; public notification delete must be per-user")
	}

	repoFile := parseRepoGoFile(t, "internal/db/notifications.go")
	if findMethod(repoFile, "NotificationRepository", "Delete") != nil {
		t.Fatalf("NotificationRepository must not expose ambiguous Delete; use HideForUser or explicit DeleteGlobal")
	}
	if findMethod(repoFile, "NotificationRepository", "HideForUser") == nil {
		t.Fatalf("NotificationRepository must expose HideForUser for per-user inbox deletion")
	}
	if findMethod(repoFile, "NotificationRepository", "DeleteGlobal") == nil {
		t.Fatalf("NotificationRepository global purge must be explicitly named DeleteGlobal")
	}
}

func parseRepoGoFile(t *testing.T, rel string) *ast.File {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	path := filepath.Join(repoRoot, rel)
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", path, err)
	}
	return file
}

func requireTypeStruct(t *testing.T, file *ast.File, typeName string) *ast.StructType {
	t.Helper()
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != typeName {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("%s is not a struct", typeName)
			}
			return st
		}
	}
	t.Fatalf("type %s not found", typeName)
	return nil
}

func requireMethod(t *testing.T, file *ast.File, receiverType, methodName string) *ast.FuncDecl {
	t.Helper()
	method := findMethod(file, receiverType, methodName)
	if method == nil {
		t.Fatalf("method %s.%s not found", receiverType, methodName)
	}
	return method
}

func findMethod(file *ast.File, receiverType, methodName string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != methodName {
			continue
		}
		if contractReceiverTypeName(fn.Recv.List[0].Type) == receiverType {
			return fn
		}
	}
	return nil
}

func contractReceiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return contractReceiverTypeName(t.X)
	default:
		return ""
	}
}

func functionCalls(fn *ast.FuncDecl, name string) bool {
	found := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

func methodCallsSelector(fn *ast.FuncDecl, receiverName, selectorName string) bool {
	found := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != selectorName {
			return true
		}
		if selectorReceiverName(sel.X) == receiverName {
			found = true
			return false
		}
		return true
	})
	return found
}

func selectorReceiverName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	default:
		return ""
	}
}
