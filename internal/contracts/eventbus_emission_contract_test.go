package contracts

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

	"github.com/wallstop/lit-ledger/internal/testutil"
)

// TestEntityServiceEmitsBusEventContract enforces the Phase 2 invariant
// that canonical entity-CRUD service methods on internal/services/*
// publish to the in-process [eventbus.Bus]. Any new mutating method
// added to a service must either:
//
//  1. Call s.bus.Publish(...) directly, OR
//  2. Call a private receiver helper whose name starts with `publish`
//     (which transitively must publish), OR
//  3. Add an explicit (file, method) entry to the allowlist below
//     with a documented rationale.
//
// Detection is AST-based per project rule 17. The walker descends into
// each method body, looking for either:
//
//   - any *ast.SelectorExpr call to `Publish` on an identifier named
//     `bus` or via the receiver field (e.g. `s.bus.Publish(...)`); or
//   - any call whose selector name starts with `publish` and whose
//     receiver is the method receiver ident (e.g. `s.publishFooEvent`).
//
// The receiver-ident heuristic is intentionally permissive: it accepts
// both `s.publishFoo()` (helper method) and `s.bus.Publish(...)`
// (direct call), and is robust against renames of the bus field name
// because the strict `s.bus.Publish` shape is matched as a fallback.
//
// Method-name list (canonical CRUD-ish surface):
//
//	Create / Update / Delete / Save / MarkAsRead / MarkAllAsRead
//	Cancel / Return / Add / Remove / Restore / Set
//
// Suffix variants (CreateConfig, UpdateLibrary, DeleteHistory, …) are
// matched via a HasPrefix check so a service that namespaces its
// resource (sync.CreateConfig vs book.Create) is still covered.
//
// Allowlist entries are (filename basename, method name) pairs with a
// short rationale comment. Files outside the canonical
// internal/services/*_service.go set are not scanned.
func TestEntityServiceEmitsBusEventContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	servicesDir := filepath.Join(repoRoot, "internal", "services")

	// Method-name prefixes that mark a CRUD-ish mutating entry point.
	// HasPrefix lets `CreateConfig`, `UpdateLibrary`, etc. all match.
	mutatingPrefixes := []string{
		"Create",
		"Update",
		"Delete",
		"Save",
		"MarkAsRead",
		"MarkAllAsRead",
		"Cancel",
		"Return",
		"Add",
		"Remove",
		"Restore",
	}

	// Allowlist: (basename, methodName). Documented rationale per
	// entry. A pair listed here is exempt from the bus-emission
	// requirement.
	type allowKey struct{ file, method string }
	allow := map[allowKey]string{
		// user_content_service.go has no bus dependency by design: the
		// content surfaces (ratings, reviews, reading status, personal
		// recommendations) ride the books topic via the BookService
		// publishers. A dedicated topic would just duplicate
		// invalidations the books topic already triggers.
		{file: "user_content_service.go", method: "DeleteRating"}:                 "rides books topic via BookService publishers",
		{file: "user_content_service.go", method: "DeleteReview"}:                 "rides books topic via BookService publishers",
		{file: "user_content_service.go", method: "DeleteReadingStatus"}:          "rides books topic via BookService publishers",
		{file: "user_content_service.go", method: "DeletePersonalRecommendation"}: "rides books topic via BookService publishers",
		// backup_service.go is the standalone BackupService (separate
		// from MegaBackupService). It does not emit bus events today
		// because there is no dashboard panel subscribing to its
		// transitions; MegaBackupService is the authoritative backup
		// surface and DOES publish.
		{file: "backup_service.go", method: "CreateBackup"}: "BackupService is legacy; MegaBackupService is the bus-publishing surface",
		{file: "backup_service.go", method: "DeleteBackup"}: "BackupService is legacy; MegaBackupService is the bus-publishing surface",
		// import_service.go DeleteImportHistory: history rows are
		// internal bookkeeping for the import wizard; the wizard
		// invalidates its own query keys on success. No bus subscriber
		// today.
		{file: "import_service.go", method: "DeleteImportHistory"}: "internal bookkeeping; no realtime subscriber",
		// notification_service.go Create publishes via the
		// `s.broadcast` -> `s.publishToBus` chain — broadcast is the
		// legacy in-process fan-out entry point and the bus emission
		// piggybacks on it. The contract walker matches `publish*`
		// helpers but not `broadcast`; the indirection is intentional
		// (legacy SSE plumbing predates the bus) and adding a direct
		// publish call would duplicate every notification frame.
		{file: "notification_service.go", method: "Create"}: "broadcast helper transitively calls publishToBus; direct publish would duplicate frames",
		// mega_backup_service.go Restore is a read-restore-only path:
		// it copies bytes back from the backup destination to the
		// target without mutating the backup record itself. The
		// dashboard does not subscribe to restore transitions today.
		{file: "mega_backup_service.go", method: "Restore"}: "restore is read-only against the backup record; no realtime subscriber",
		// auth_service.go identity session/invitation mutations are
		// security surfaces with no realtime entity topic today. The
		// API returns one-time bearer/invitation tokens synchronously,
		// and broad bus fan-out would risk accidental secret handling
		// without a subscriber contract to consume it.
		{file: "auth_service.go", method: "CreateRecoverySession"}: "identity token issuance has no realtime subscriber and must stay narrowly returned",
		{file: "auth_service.go", method: "CreateInvitation"}:      "invitation token issuance has no realtime subscriber and must stay narrowly returned",
		// profile_service.go UpdateProfile mutates the caller's own
		// account/preferences only. It is a per-principal self-service
		// surface with no shared entity topic: a profile/preferences change
		// is visible only to the owning session, which refetches its own
		// profile, so there is no realtime subscriber to fan out to. The
		// ProfileService is deliberately constructed without a bus
		// dependency.
		{file: "profile_service.go", method: "UpdateProfile"}: "per-principal self-service profile/preferences mutation; owning session refetches, no shared entity topic or realtime subscriber",
		// config_service.go Set/SetMany/Delete publish via
		// publishConfigEvent which the contract recognises by prefix.
		// No allowlist entry needed.
	}

	// Scan only files matching internal/services/*_service.go.
	files := testutil.WalkGoSourceFiles(t, []string{servicesDir}, testutil.WalkOptions{
		IncludeTests: false,
	})
	var serviceFiles []string
	for _, p := range files {
		base := filepath.Base(p)
		if strings.HasSuffix(base, "_service.go") {
			serviceFiles = append(serviceFiles, p)
		}
	}
	if len(serviceFiles) == 0 {
		t.Fatalf("no *_service.go files discovered under %q — walker drift?", servicesDir)
	}

	fset := token.NewFileSet()
	var violations []string
	for _, path := range serviceFiles {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		base := filepath.Base(path)

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv == nil || fn.Name == nil {
				continue
			}
			methodName := fn.Name.Name
			if !hasAnyPrefix(methodName, mutatingPrefixes) {
				continue
			}
			if _, ok := allow[allowKey{file: base, method: methodName}]; ok {
				continue
			}
			recvIdent := receiverIdentName(fn.Recv)
			if hasBusEmission(fn.Body, recvIdent) {
				continue
			}
			pos := fset.Position(fn.Pos())
			receiverType := receiverTypeName(fn.Recv)
			violations = append(violations, fmt.Sprintf(
				"%s: method (%s).%s at line %d has no bus emission — add %s.publish<Resource>Event(...) or %s.bus.Publish(...) (or extend the allowlist with rationale)",
				path, receiverType, methodName, pos.Line, recvIdent, recvIdent,
			))
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("entity service bus-emission contract violations:\n  %s", strings.Join(violations, "\n  "))
	}
}

// hasAnyPrefix reports whether s begins with any of the given prefixes.
func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// receiverIdentName returns the local name of the method receiver ident
// (e.g. `s` in `func (s *FooService) M()`). Empty when the receiver is
// anonymous (which is rare on the canonical service shapes).
func receiverIdentName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	field := recv.List[0]
	if len(field.Names) == 0 {
		return ""
	}
	return field.Names[0].Name
}

// receiverTypeName returns the *FooService struct type name from the
// receiver field list, dereferencing pointer receivers.
func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	field := recv.List[0]
	switch t := field.Type.(type) {
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.Ident:
		return t.Name
	}
	return ""
}

// hasBusEmission reports whether body contains a recognised
// publish-shaped call. The walker accepts:
//
//   - <recv>.<helperName>(...) where helperName starts with `publish`
//     (lowercase p, e.g. publishBookEvent, publishToBus).
//   - <recv>.bus.Publish(...) — the explicit shape that wraps an
//     eventbus.Event.
//   - <anything>.Publish(...) where the receiver chain ends in `bus`
//     (s.bus.Publish, b.Publish on a bus parameter — covers helper
//     functions that take *eventbus.Bus directly).
func hasBusEmission(body *ast.BlockStmt, recvName string) bool {
	var found bool
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return true
		}
		// Pattern A: receiver.publish*(...) — helper method on the
		// service's receiver ident.
		if recvName != "" {
			if recvIdent, ok := sel.X.(*ast.Ident); ok && recvIdent.Name == recvName {
				if strings.HasPrefix(sel.Sel.Name, "publish") {
					found = true
					return false
				}
			}
		}
		// Pattern B: <anything>.Publish(...) where the immediate left-
		// hand selector segment is a field/ident named `bus`. Catches
		// `s.bus.Publish(...)`, `svc.bus.Publish(...)`, and a bare
		// `bus.Publish(...)` parameter.
		if sel.Sel.Name == "Publish" {
			if isBusReceiver(sel.X) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// isBusReceiver reports whether expr's deepest ident or selector name
// is `bus` — so `s.bus`, `svc.bus`, and `bus` all qualify, while
// `s.broadcast` does not.
func isBusReceiver(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "bus"
	case *ast.SelectorExpr:
		return e.Sel != nil && e.Sel.Name == "bus"
	}
	return false
}
