package services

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

// allowedNotificationProducers is the explicit allowlist of production
// notification producers, keyed by "file:funcName" (file is the base name).
// It is EMPTY today: no production .go file calls Create on a
// *NotificationService.
//
// Before adding a production notification producer, make Web Push
// (internal/notifications/webpush.go), SNS (internal/notifications/sns.go),
// and the /api/events bus frame (NotificationService.publishToBus +
// EventsHandler.Stream) membership-aware, or library-scoped/SYSTEM notification
// content will fan out across library boundaries. Then add an explicit
// allowlist entry with justification.
var allowedNotificationProducers = map[string]string{}

// TestNoUnscopedNotificationProducerUntilFanoutFiltered is a source-contract
// tripwire. It fails if any NON-TEST production .go file under internal/ and
// cmd/ becomes a notification PRODUCER — i.e. calls .Create(...) on a value of
// type *NotificationService / *services.NotificationService — while the fan-out
// remains unfiltered.
//
// Why a tripwire at all: NotificationService.Create has no production producer
// today, so two fan-out paths are dormant but UNFILTERED — (1) Web Push / SNS
// send full title+body to all devices across all users, and (2) publishToBus
// emits {id,type,category} on eventbus.TopicNotifications and EventsHandler.Stream
// does no per-user/library filtering, leaking a notification's existence +
// category to any authed /api/events subscriber. The moment a production call
// site starts producing library-scoped or SYSTEM notifications, those paths
// would leak across library boundaries. This test prevents silently wiring such
// a producer before the fan-out is made membership-aware.
//
// Detection approach (chosen: AST type-resolution, NOT lexical scanning):
// for each scanned file the test resolves the local import name(s) of
// internal/services via testutil.ImportLocalNames (so aliased/dot-imported
// shapes are honored, per rule 19), walks via testutil.WalkGoSourceFiles
// (rule 23), parses with go/parser and reads token positions (rule 17), and
// identifies identifiers/fields whose type is *NotificationService /
// *services.NotificationService from four shapes:
//   - (a) := / var locals whose RHS constructs a NotificationService — a call
//     to NewNotificationService (or <services>.NewNotificationService) or a
//     direct &NotificationService{...} / NotificationService{...} literal,
//   - (b) struct fields typed *[services.]NotificationService,
//   - (c) function/method params typed *[services.]NotificationService,
//   - (d) method receivers typed *[services.]NotificationService, so an
//     in-method self-call s.Create(...) is resolved.
//
// It then flags any *ast.CallExpr whose Fun is an *ast.SelectorExpr with
// Sel.Name == "Create" and whose receiver resolves to one of those
// identifiers/fields (a bare ident for a local/param/receiver, or a SelectorExpr
// X.field whose trailing selector is a known producer field).
//
// notification_service.go itself is scanned (NOT skipped): its only .Create call
// is s.repo.Create, whose receiver s.repo selects the `repo` field — typed
// *db.NotificationRepository, not *NotificationService — so it is correctly not
// flagged. Skipping the whole file would instead let a future producer added
// there (most plausibly an s.Create self-call wrapper) slip past the guard,
// which is exactly the bypass shape (d) above now closes.
//
// Limits (kept honest): the receiver resolution is name-based within the file —
// a producer field name is matched on the trailing selector of the call
// receiver regardless of the base expression, and a producer local/param/receiver
// is matched by identifier name within the enclosing func. It does NOT do full
// cross-file type inference, so a *NotificationService obtained indirectly
// (returned from a helper that the scanner cannot type, stored into an
// interface, or aliased through a differently-typed variable) is out of scope.
// Construction (constructor or literal), injection (field/param), and self-call
// (receiver) are the realistic "new producer" wirings, and each trips the guard.
func TestNoUnscopedNotificationProducerUntilFanoutFiltered(t *testing.T) {
	t.Parallel()

	repoRoot := notificationGuardRepoRoot(t)
	roots := []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
	}
	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{})

	var violations []string
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		for _, prod := range collectNotificationProducerCalls(fileAST) {
			base := filepath.Base(path)
			key := base + ":" + prod.funcName
			if _, allowed := allowedNotificationProducers[key]; allowed {
				continue
			}
			pos := fset.Position(prod.pos)
			violations = append(violations, fmt.Sprintf(
				"%s:%d: %s produces a notification via NotificationService.Create; %s",
				filepath.ToSlash(pos.Filename), pos.Line, key, prod.receiverDesc,
			))
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"production notification producer(s) found while the fan-out is still unfiltered:\n%s\n\n"+
				"Before adding a production notification producer, make Web Push "+
				"(internal/notifications/webpush.go), SNS (internal/notifications/sns.go), and the "+
				"/api/events bus frame (NotificationService.publishToBus + EventsHandler.Stream) "+
				"membership-aware, or library-scoped/SYSTEM notification content will fan out across "+
				"library boundaries. Then add an explicit allowlist entry (allowedNotificationProducers) "+
				"with justification.",
			strings.Join(violations, "\n"),
		)
	}
}

// notificationProducerCall records a flagged NotificationService.Create call.
type notificationProducerCall struct {
	funcName     string // enclosing function/method name (or "<file>" at file scope)
	pos          token.Pos
	receiverDesc string // human-readable description of the resolved receiver
}

// collectNotificationProducerCalls is the single detection seam shared by the
// repo-wide tripwire and its unit self-tests. It returns every
// NotificationService.Create producer call in fileAST. The receiver of each
// .Create call must resolve to a *[services.]NotificationService value via one
// of the four recognized shapes (constructor- or composite-literal-assigned
// local, struct field, function param, or method receiver). See the test doc
// comment for the approach and its limits.
func collectNotificationProducerCalls(fileAST *ast.File) []notificationProducerCall {
	servicesLocalNames, servicesDotImported, _ := testutil.ImportLocalNames(fileAST, "github.com/wallstop/lit-ledger/internal/services")
	// Inside package services the type is referenced unqualified.
	unqualified := fileAST.Name != nil && fileAST.Name.Name == "services"

	matcher := notificationServiceTypeMatcher{
		localNames:  servicesLocalNames,
		dotImported: servicesDotImported,
		unqualified: unqualified,
	}

	// Producer struct field names are file-global (a field declared on any
	// struct in the file). A .Create call on X.<field> where <field> is one of
	// these is a producer regardless of the base expression X.
	producerFields := matcher.collectProducerFieldNames(fileAST)

	var out []notificationProducerCall
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		funcName := fn.Name.Name
		producerLocals := matcher.collectProducerLocalNames(fn)

		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Create" {
				return true
			}
			switch recv := sel.X.(type) {
			case *ast.Ident:
				if _, isLocal := producerLocals[recv.Name]; isLocal {
					out = append(out, notificationProducerCall{
						funcName:     funcName,
						pos:          sel.Sel.Pos(),
						receiverDesc: "receiver " + recv.Name + " is a *NotificationService",
					})
				}
			case *ast.SelectorExpr:
				if _, isField := producerFields[recv.Sel.Name]; isField {
					out = append(out, notificationProducerCall{
						funcName:     funcName,
						pos:          sel.Sel.Pos(),
						receiverDesc: "field ." + recv.Sel.Name + " is a *NotificationService",
					})
				}
			}
			return true
		})
	}
	return out
}

// notificationServiceTypeMatcher resolves whether an AST type expression denotes
// *NotificationService (in-package) or *<servicesLocal>.NotificationService
// (out-of-package), honoring aliased and dot imports of internal/services.
type notificationServiceTypeMatcher struct {
	localNames  map[string]struct{}
	dotImported bool
	unqualified bool
}

// isPointerToNotificationService reports whether expr is *NotificationService
// or *<servicesLocal>.NotificationService.
func (m notificationServiceTypeMatcher) isPointerToNotificationService(expr ast.Expr) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	return m.isNotificationServiceTypeName(star.X)
}

// isNotificationServiceTypeName reports whether expr names the
// NotificationService type: a bare Ident "NotificationService" when the file is
// the services package or dot-imports it, or a SelectorExpr <servicesLocal>.NotificationService
// whose package qualifier is a known local name of internal/services.
func (m notificationServiceTypeMatcher) isNotificationServiceTypeName(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		if t.Name != "NotificationService" {
			return false
		}
		return m.unqualified || m.dotImported
	case *ast.SelectorExpr:
		if t.Sel.Name != "NotificationService" {
			return false
		}
		pkgIdent, ok := t.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, known := m.localNames[pkgIdent.Name]
		return known
	default:
		return false
	}
}

// isNewNotificationServiceCall reports whether expr is a call to
// NewNotificationService or <servicesLocal>.NewNotificationService.
func (m notificationServiceTypeMatcher) isNewNotificationServiceCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		if fn.Name != "NewNotificationService" {
			return false
		}
		return m.unqualified || m.dotImported
	case *ast.SelectorExpr:
		if fn.Sel.Name != "NewNotificationService" {
			return false
		}
		pkgIdent, ok := fn.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, known := m.localNames[pkgIdent.Name]
		return known
	default:
		return false
	}
}

// isNotificationServiceConstruction reports whether expr constructs a
// NotificationService value, via the NewNotificationService constructor (the
// canonical wiring seam), a direct composite literal — &NotificationService{...}
// / NotificationService{...} / &<servicesLocal>.NotificationService{...} — or the
// builtin new(NotificationService); all three bypass shapes yield a
// *NotificationService. Recognizing the literal and new() keeps the constructor
// from being a blind spot: a producer that hand-builds the struct and calls
// .Create is still resolved.
func (m notificationServiceTypeMatcher) isNotificationServiceConstruction(expr ast.Expr) bool {
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unary.X
	}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		return m.isNotificationServiceTypeName(lit.Type)
	}
	// new(NotificationService) — the builtin new whose type argument is the
	// service type. Returns *NotificationService exactly like &NotificationService{}.
	if call, ok := expr.(*ast.CallExpr); ok {
		if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "new" && len(call.Args) == 1 {
			if m.isNotificationServiceTypeName(call.Args[0]) {
				return true
			}
		}
	}
	return m.isNewNotificationServiceCall(expr)
}

// collectProducerFieldNames returns the names of all struct fields in fileAST
// whose declared type is *[services.]NotificationService.
func (m notificationServiceTypeMatcher) collectProducerFieldNames(fileAST *ast.File) map[string]struct{} {
	fields := map[string]struct{}{}
	ast.Inspect(fileAST, func(node ast.Node) bool {
		st, ok := node.(*ast.StructType)
		if !ok || st.Fields == nil {
			return true
		}
		for _, field := range st.Fields.List {
			if !m.isPointerToNotificationService(field.Type) {
				continue
			}
			for _, name := range field.Names {
				fields[name.Name] = struct{}{}
			}
		}
		return true
	})
	return fields
}

// collectProducerLocalNames returns the names of identifiers within fn that hold
// a *[services.]NotificationService: function/method params typed as the
// service, plus local := / var bindings whose value is a NewNotificationService
// call or whose declared type is *[services.]NotificationService.
func (m notificationServiceTypeMatcher) collectProducerLocalNames(fn *ast.FuncDecl) map[string]struct{} {
	locals := map[string]struct{}{}

	addFromFieldList := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, field := range fl.List {
			if !m.isPointerToNotificationService(field.Type) {
				continue
			}
			for _, name := range field.Names {
				if name.Name != "_" {
					locals[name.Name] = struct{}{}
				}
			}
		}
	}
	// The method receiver is scanned alongside the params so a self-call
	// (`func (s *NotificationService) NotifyX() { s.Create(...) }`) is resolved
	// as a producer. Self-calls are the most likely production producer shape
	// inside a NotificationService method, so the guard must see them — without
	// this, removing the old whole-file skip of notification_service.go would be
	// hollow.
	addFromFieldList(fn.Recv)
	if fn.Type != nil {
		addFromFieldList(fn.Type.Params)
	}

	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			// name := NewNotificationService(...) / &NotificationService{...}
			if len(n.Lhs) == len(n.Rhs) {
				for i, rhs := range n.Rhs {
					if !m.isNotificationServiceConstruction(rhs) {
						continue
					}
					if ident, ok := n.Lhs[i].(*ast.Ident); ok && ident.Name != "_" {
						locals[ident.Name] = struct{}{}
					}
				}
			}
		case *ast.ValueSpec:
			// var name *services.NotificationService = ...
			if n.Type != nil && m.isPointerToNotificationService(n.Type) {
				for _, name := range n.Names {
					if name.Name != "_" {
						locals[name.Name] = struct{}{}
					}
				}
			}
			// var name = NewNotificationService(...) / &NotificationService{...}
			if len(n.Values) == len(n.Names) {
				for i, val := range n.Values {
					if !m.isNotificationServiceConstruction(val) {
						continue
					}
					if n.Names[i].Name != "_" {
						locals[n.Names[i].Name] = struct{}{}
					}
				}
			}
		}
		return true
	})
	return locals
}

func notificationGuardRepoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	// internal/services/<thisFile> -> repo root is two dirs up.
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

// TestNotificationProducerDetectorLogic proves the detector's predicate over
// parser-on-string fixtures (no real files), per rule 19: a contract test
// carries its own unit coverage so a future refactor cannot silently disarm it.
// It exercises the positive shapes (constructor-assigned local, struct field,
// function param, method-receiver self-call, composite-literal construction, and
// new(NotificationService) construction — across in-package, aliased-import, and
// dot-import forms) and the negative
// shapes (.Create on some other type; .Create on a same-named field/local of a
// DIFFERENT type; a non-Create call; s.repo.Create on a non-producer field).
func TestNotificationProducerDetectorLogic(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		src       string
		wantFuncs []string // enclosing func names expected to be flagged (sorted)
	}{
		{
			name: "in-package constructor-assigned local IS flagged",
			src: `package services
func produce() {
	svc := NewNotificationService(nil, nil, nil, nil)
	svc.Create(nil, nil)
}`,
			wantFuncs: []string{"produce"},
		},
		{
			name: "in-package struct field IS flagged",
			src: `package services
type wiring struct{ notificationSvc *NotificationService }
func (w *wiring) run() {
	w.notificationSvc.Create(nil, nil)
}`,
			wantFuncs: []string{"run"},
		},
		{
			name: "in-package function param IS flagged",
			src: `package services
func produce(n *NotificationService) {
	n.Create(nil, nil)
}`,
			wantFuncs: []string{"produce"},
		},
		{
			name: "in-package method self-call via receiver IS flagged",
			src: `package services
type NotificationService struct{}
func (s *NotificationService) Create(a, b any) {}
func (s *NotificationService) NotifyBookSaved() {
	s.Create(nil, nil)
}`,
			wantFuncs: []string{"NotifyBookSaved"},
		},
		{
			name: "in-package composite-literal local IS flagged",
			src: `package services
type NotificationService struct{}
func (s *NotificationService) Create(a, b any) {}
func wire() {
	svc := &NotificationService{}
	svc.Create(nil, nil)
}`,
			wantFuncs: []string{"wire"},
		},
		{
			name: "out-of-package composite-literal local IS flagged",
			src: `package api
import "github.com/wallstop/lit-ledger/internal/services"
func wire() {
	svc := &services.NotificationService{}
	svc.Create(nil, nil)
}`,
			wantFuncs: []string{"wire"},
		},
		{
			name: "in-package new(NotificationService) local IS flagged",
			src: `package services
type NotificationService struct{}
func (s *NotificationService) Create(a, b any) {}
func wire() {
	svc := new(NotificationService)
	svc.Create(nil, nil)
}`,
			wantFuncs: []string{"wire"},
		},
		{
			name: "out-of-package new(services.NotificationService) local IS flagged",
			src: `package api
import "github.com/wallstop/lit-ledger/internal/services"
func wire() {
	svc := new(services.NotificationService)
	svc.Create(nil, nil)
}`,
			wantFuncs: []string{"wire"},
		},
		{
			// Mirrors the real notification_service.go now that the file is
			// scanned rather than skipped: the receiver s IS a producer, but the
			// only .Create call targets s.repo (a *NotificationRepository field),
			// so nothing is flagged. This is the regression guard proving the
			// removed whole-file skip is safe.
			name: "in-package s.repo.Create on a non-producer field is NOT flagged",
			src: `package services
type NotificationRepository struct{}
func (r *NotificationRepository) Create(a, b any) (int, error) { return 0, nil }
type NotificationService struct{ repo *NotificationRepository }
func (s *NotificationService) Create(a, b any) (int, error) {
	return s.repo.Create(a, b)
}`,
			wantFuncs: nil,
		},
		{
			name: "out-of-package aliased-import param IS flagged",
			src: `package api
import svcpkg "github.com/wallstop/lit-ledger/internal/services"
func produce(n *svcpkg.NotificationService) {
	n.Create(nil, nil)
}`,
			wantFuncs: []string{"produce"},
		},
		{
			name: "out-of-package default-import field IS flagged",
			src: `package api
import "github.com/wallstop/lit-ledger/internal/services"
type deps struct{ notifications *services.NotificationService }
func (d *deps) run() {
	d.notifications.Create(nil, nil)
}`,
			wantFuncs: []string{"run"},
		},
		{
			name: "out-of-package dot-import constructor-local IS flagged",
			src: `package api
import . "github.com/wallstop/lit-ledger/internal/services"
func produce() {
	svc := NewNotificationService(nil, nil, nil, nil)
	svc.Create(nil, nil)
}`,
			wantFuncs: []string{"produce"},
		},
		{
			name: ".Create on an unrelated type is NOT flagged",
			src: `package services
type other struct{}
func (o *other) Create(a, b any) {}
func run() {
	o := &other{}
	o.Create(nil, nil)
}`,
			wantFuncs: nil,
		},
		{
			name: ".Create on a same-named field of a different type is NOT flagged",
			src: `package api
import "github.com/wallstop/lit-ledger/internal/services"
type deps struct{ notifications *somethingElse }
type somethingElse struct{}
func (s *somethingElse) Create(a, b any) {}
var _ = services.NotificationService{}
func (d *deps) run() {
	d.notifications.Create(nil, nil)
}`,
			wantFuncs: nil,
		},
		{
			name: "non-Create call on the service is NOT flagged",
			src: `package services
func run(n *NotificationService) {
	n.Subscribe()
}`,
			wantFuncs: nil,
		},
		{
			name: "bare NewNotificationService without .Create is NOT flagged",
			src: `package services
func run() {
	svc := NewNotificationService(nil, nil, nil, nil)
	_ = svc
}`,
			wantFuncs: nil,
		},
		{
			name: "out-of-package unqualified NotificationService without dot-import is NOT flagged",
			src: `package api
type NotificationService struct{}
func (n *NotificationService) Create(a, b any) {}
func run(n *NotificationService) {
	n.Create(nil, nil)
}`,
			wantFuncs: nil,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, "fixture.go", tc.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("ParseFile fixture: %v", err)
			}
			got := collectNotificationProducerCalls(fileAST)
			var gotFuncs []string
			for _, p := range got {
				gotFuncs = append(gotFuncs, p.funcName)
			}
			sort.Strings(gotFuncs)
			want := append([]string(nil), tc.wantFuncs...)
			sort.Strings(want)
			if len(gotFuncs) != len(want) {
				t.Fatalf("flagged funcs = %v, want %v", gotFuncs, want)
			}
			for i := range gotFuncs {
				if gotFuncs[i] != want[i] {
					t.Fatalf("flagged funcs = %v, want %v", gotFuncs, want)
				}
			}
		})
	}
}
