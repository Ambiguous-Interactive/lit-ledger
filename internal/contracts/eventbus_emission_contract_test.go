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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// eventbusImportPath is the canonical import path for the in-process
// event bus. A service struct can only publish if it depends on this
// package via a struct field of type *eventbus.Bus / eventbus.Bus.
const eventbusImportPath = "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"

// mutatingMethodPrefixes marks CRUD-ish mutating entry points. HasPrefix
// lets `CreateConfig`, `UpdateLibrary`, `DeleteHistory`, etc. all match
// so a service that namespaces its resource is still covered.
var mutatingMethodPrefixes = []string{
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

// busHavingMethodAllow is the per-(file, method) allowlist that survives
// the structural redesign. Every entry here lives on a service struct
// that DOES depend on the event bus (can publish) but where a specific
// mutating method is a documented, intentional non-publisher. A
// bus-FREE service needs no entry: it is exempt as a whole because its
// struct cannot publish (see TestEntityServiceEmitsBusEventContract).
//
// The redesign did not eliminate list maintenance — it shifted most of it
// from per-METHOD entries to per-FILE intentionality (see
// expectedBusFreeServices) and kept these 3 genuinely per-method
// exemptions. The net is a modest reduction plus clearer intent, not a
// maintenance-free contract.
//
// CRITICAL: every basename here MUST classify as bus-having. The
// guard in TestBusHavingAllowlistEntriesAreBusHavingServices fails if an
// allowlist entry's file is ever reclassified as bus-free (which would
// mean the entry is dead weight and the whole struct is already exempt).
type allowKey struct{ file, method string }

var busHavingMethodAllow = map[allowKey]string{
	// import_service.go DeleteImportHistory: history rows are internal
	// bookkeeping for the import wizard; the wizard invalidates its own
	// query keys on success. No bus subscriber today. ImportService DOES
	// hold a bus field, so this stays a per-method exemption.
	{file: "import_service.go", method: "DeleteImportHistory"}:             "internal bookkeeping; no realtime subscriber",
	{file: "import_service.go", method: "DeleteImportHistoryForPrincipal"}: "authorization wrapper for import-history bookkeeping delete; no realtime subscriber",
	// Principal-aware book wrappers only perform authorization before
	// delegating to Create/Update/Delete, which already publish exactly
	// one event. A direct publish here would double-emit.
	{file: "book_service.go", method: "CreateForPrincipal"}: "authorization wrapper delegates to Create, which publishes; direct publish would duplicate events",
	{file: "book_service.go", method: "UpdateForPrincipal"}: "authorization wrapper delegates to Update, which publishes; direct publish would duplicate events",
	{file: "book_service.go", method: "DeleteForPrincipal"}: "authorization wrapper delegates to Delete, which publishes; direct publish would duplicate events",
	// Principal-aware loan return wrapper enforces library edit permission,
	// then delegates to the publishing mutation.
	{file: "loan_service.go", method: "ReturnForPrincipal"}: "authorization wrapper delegates to Return, which publishes; direct publish would duplicate events",
	// notification_service.go Create publishes via the
	// `s.broadcast` -> `s.publishToBus` chain — broadcast is the legacy
	// in-process fan-out entry point and the bus emission piggybacks on
	// it. The contract walker matches `publish*` helpers but not
	// `broadcast`; the indirection is intentional (legacy SSE plumbing
	// predates the bus) and adding a direct publish call would duplicate
	// every notification frame.
	{file: "notification_service.go", method: "Create"}: "broadcast helper transitively calls publishToBus; direct publish would duplicate frames",
	// mega_backup_service.go Restore is a read-restore-only path: it
	// copies bytes back from the backup destination to the target
	// without mutating the backup record itself. The dashboard does not
	// subscribe to restore transitions today. MegaBackupService DOES hold
	// a bus field, so this stays a per-method exemption.
	{file: "mega_backup_service.go", method: "Restore"}: "restore is read-only against the backup record; no realtime subscriber",
}

// expectedBusFreeServices is the per-FILE intentionality anchor for the
// structural classification: these *_service.go basenames are constructed
// WITHOUT an event-bus dependency by design, so all of their mutating
// methods are exempt as a whole. It is a deliberate trade-off, not a way to
// stop maintaining a list: the redesign replaced ~12 per-METHOD allowlist
// entries with 9 per-FILE entries here plus 3 surviving per-method entries
// (busHavingMethodAllow) — a modest net reduction whose real win is that
// each exemption is now anchored at the struct that earns it.
//
// The table is backed by a drift backstop, not blind trust:
// TestExpectedBusFreeServicesMatchASTClassification asserts the AST-derived
// bus-free set equals this table EXACTLY. Adding a `bus *eventbus.Bus`
// field to one of these makes the AST classify it bus-having, drifting it
// out of the derived set, so the test fails loudly and re-engages strict
// per-method enforcement automatically; adding a new bus-free service
// forces a conscious entry here.
var expectedBusFreeServices = map[string]string{
	"auth_service.go":             "IdentityService issues one-time security tokens with no realtime entity topic; constructed without a bus",
	"backup_service.go":           "legacy BackupService; MegaBackupService is the bus-publishing backup surface",
	"profile_service.go":          "per-principal self-service profile/preferences/erasure; owning session refetches, no shared entity topic",
	"user_content_service.go":     "ratings/reviews/reading-status/recommendations ride the books topic via BookService publishers",
	"report_service.go":           "UGC report flags surface through the admin queue poll; no shared entity topic to publish",
	"filesystem_service.go":       "read-only filesystem browser over an allowlist of canonical roots; no entity it could publish",
	"identity_cleanup_service.go": "background retention sweeper for ephemeral identity rows; deletions are internal GC with no realtime subscriber",
	"overlap_service.go":          "read-only edition-overlap projection over a repository handle; owns no mutable entity",
	"recommendation_service.go":   "provider-registry + discovery façade; recommendation surfaces refetch on demand, no shared entity topic",
	"source_scheduler_service.go": "connector scheduler that drives sync jobs; the SyncService it invokes owns the bus emissions",
}

// serviceClassification records the AST-derived bus dependency status of
// the service-shaped struct(s) declared in a single *_service.go file.
type serviceClassification struct {
	basename string
	// busHavingTypes are receiver struct type names in the file that
	// declare an eventbus.Bus field.
	busHavingTypes map[string]struct{}
	// hasServiceStruct is true when the file declares at least one
	// *Service struct (the canonical receiver shape). Files with none
	// (pure helper/DTO files) are neither bus-free nor bus-having for
	// classification-coverage purposes.
	hasServiceStruct bool
}

// busHaving reports whether the named receiver type in this file
// declares an eventbus dependency.
func (c serviceClassification) busHaving(receiverType string) bool {
	_, ok := c.busHavingTypes[receiverType]
	return ok
}

// classifyServiceFiles parses every *_service.go file under servicesDir
// ONCE and returns, keyed by basename, which struct types declare an
// eventbus.Bus field, alongside the parsed *ast.File for each path so
// callers can reuse the parse instead of re-parsing. Detection is
// AST-based (rule 17) and resolves the eventbus import-local name(s) via
// testutil.ImportLocalNames (rule 19) so an aliased or dot-imported event
// bus cannot bypass classification.
func classifyServiceFiles(t *testing.T, fset *token.FileSet, serviceFiles []string) (map[string]serviceClassification, map[string]*ast.File) {
	t.Helper()

	out := make(map[string]serviceClassification, len(serviceFiles))
	parsed := make(map[string]*ast.File, len(serviceFiles))
	for _, path := range serviceFiles {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		base := filepath.Base(path)
		parsed[base] = file

		busNames, busDotImported, _ := testutil.ImportLocalNames(file, eventbusImportPath)

		cls := serviceClassification{
			basename:       base,
			busHavingTypes: map[string]struct{}{},
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				if strings.HasSuffix(ts.Name.Name, "Service") {
					cls.hasServiceStruct = true
				}
				if structHasBusField(st, busNames, busDotImported) {
					cls.busHavingTypes[ts.Name.Name] = struct{}{}
				}
			}
		}
		out[base] = cls
	}
	return out, parsed
}

// structHasBusField reports whether st declares a DIRECT field — named OR
// embedded — whose type is *eventbus.Bus or eventbus.Bus, honoring the
// eventbus import local name(s) (and a dot-import, which surfaces the type
// as the bare ident `Bus`). Embedded fields work because go/ast represents
// them as fields with empty Names, and this iterates every field in
// st.Fields.List regardless of name (verified by TestStructHasBusFieldDetection).
//
// DETECTED: bus *eventbus.Bus, bus eventbus.Bus, embedded *eventbus.Bus /
// eventbus.Bus, aliased-import fields (eb "...eventbus"; field *eb.Bus),
// and dot-imported bare Bus.
//
// NOT DETECTED (deliberate; these are over-engineering for shapes the
// codebase forbids by convention):
//   - a bus reached transitively through an embedded helper struct of a
//     DIFFERENT type (only the direct field type is inspected),
//   - an interface-typed bus field, and
//   - a same-file `type X = eventbus.Bus` alias used as the field type.
//
// The detection gap is CONTAINED, not silent. TestExpectedBusFreeServicesMatchASTClassification
// does an EXACT match between the AST-derived bus-free set and
// expectedBusFreeServices, so any false-negative (a bus-having service
// misclassified as bus-free) lands in derivedBusFree but NOT the table →
// that test FAILS LOUDLY, forcing a human to consciously classify the
// service rather than letting it sail through unenforced. (Probe-verified:
// a service whose only bus reference is interface-typed is missed by shape
// detection, lands in derivedBusFree, and trips that drift guard.)
func structHasBusField(st *ast.StructType, busNames map[string]struct{}, busDotImported bool) bool {
	if st.Fields == nil {
		return false
	}
	for _, field := range st.Fields.List {
		if isBusFieldType(field.Type, busNames, busDotImported) {
			return true
		}
	}
	return false
}

// isBusFieldType reports whether expr names the eventbus.Bus type,
// dereferencing a leading pointer.
func isBusFieldType(expr ast.Expr, busNames map[string]struct{}, busDotImported bool) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch t := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := t.X.(*ast.Ident)
		if !ok || t.Sel == nil || t.Sel.Name != "Bus" {
			return false
		}
		_, ok = busNames[pkg.Name]
		return ok
	case *ast.Ident:
		// A dot-imported eventbus surfaces the type as bare `Bus`.
		return busDotImported && t.Name == "Bus"
	}
	return false
}

// TestEntityServiceEmitsBusEventContract enforces that canonical
// entity-CRUD methods on internal/services/* service structs that
// STRUCTURALLY depend on the event bus actually publish to it. The
// invariant is scoped by structure, not by naming accident:
//
//   - A service struct with NO event-bus dependency (no *eventbus.Bus
//     field) is exempt as a whole — its methods structurally cannot
//     publish, so requiring them to is meaningless. This auto-covers
//     ProfileService (DeleteAccount, DeactivateAccount, UpdateProfile),
//     and every method on auth/backup/user_content services, with NO
//     per-method allowlist entries.
//
//   - A service struct that DOES hold a *eventbus.Bus field must, for
//     every mutating method, either:
//     1. Call s.bus.Publish(...) directly, OR
//     2. Call a private receiver helper whose name starts with
//     `publish` (which transitively must publish), OR
//     3. Appear in busHavingMethodAllow with a documented rationale.
//
// Detection is AST-based per project rule 17. Receiver type → bus
// dependency is resolved from the struct field declarations in the SAME
// file (classifyServiceFiles); the eventbus import-local name is
// resolved via testutil.ImportLocalNames per rule 19.
//
// Drift protection (so the structural exemption cannot silently rot):
//
//   - TestExpectedBusFreeServicesMatchASTClassification pins the set of
//     bus-free services to expectedBusFreeServices. Adding a bus field
//     to profile_service.go re-engages enforcement automatically.
//   - TestBusHavingAllowlistEntriesAreBusHavingServices keeps the
//     per-method allowlist honest: every entry must live on a service
//     classified bus-having (otherwise the whole struct is already
//     exempt and the entry is dead weight).
//   - This test fails loudly if zero services classify either way.
func TestEntityServiceEmitsBusEventContract(t *testing.T) {
	t.Parallel()

	fset, serviceFiles := loadServiceFiles(t)
	classifications, parsedFiles := classifyServiceFiles(t, fset, serviceFiles)

	var (
		violations []string
		scanned    int
		exempted   int
		enforced   int
	)
	for _, path := range serviceFiles {
		base := filepath.Base(path)
		file := parsedFiles[base]
		methods := collectReceiverMethods(file)
		cls := classifications[base]

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv == nil || fn.Name == nil {
				continue
			}
			methodName := fn.Name.Name
			if !hasAnyPrefix(methodName, mutatingMethodPrefixes) {
				continue
			}
			scanned++

			receiverType := receiverTypeName(fn.Recv)

			// Structural exemption: a receiver whose struct has no bus
			// dependency cannot publish. Skip it wholesale.
			if !cls.busHaving(receiverType) {
				exempted++
				continue
			}
			enforced++

			if _, ok := busHavingMethodAllow[allowKey{file: base, method: methodName}]; ok {
				continue
			}
			if hasBusEmission(fn, methods) {
				continue
			}
			recvIdent := receiverIdentName(fn.Recv)
			pos := fset.Position(fn.Pos())
			violations = append(violations, fmt.Sprintf(
				"%s: method (%s).%s at line %d is on a bus-HAVING service but has no bus emission — add %s.publish<Resource>Event(...) or %s.bus.Publish(...) (or extend busHavingMethodAllow with rationale)",
				path, receiverType, methodName, pos.Line, recvIdent, recvIdent,
			))
		}
	}

	// Coverage guard: a classification that yields zero enforced or zero
	// exempted methods means the AST signal silently broke. Both classes
	// must be populated for the contract to be meaningful.
	if scanned == 0 {
		t.Fatalf("scanned 0 mutating methods across %d service files — walker or prefix-matching drift?", len(serviceFiles))
	}
	if enforced == 0 {
		t.Fatalf(
			"classified 0 mutating methods as bus-HAVING (enforced) across %d service files — eventbus field detection is broken, so the contract enforces nothing:\n%s",
			len(serviceFiles), classificationDiagnostics(classifications),
		)
	}
	if exempted == 0 {
		t.Fatalf(
			"classified 0 mutating methods as bus-free (exempted) across %d service files — structural exemption is broken:\n%s",
			len(serviceFiles), classificationDiagnostics(classifications),
		)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"entity service bus-emission contract violations (scanned=%d enforced=%d exempted=%d):\n  %s\n\nclassification:\n%s",
			scanned, enforced, exempted,
			strings.Join(violations, "\n  "),
			classificationDiagnostics(classifications),
		)
	}
}

// TestExpectedBusFreeServicesMatchASTClassification is the data-driven
// drift guard: the AST-derived set of bus-free service files must equal
// expectedBusFreeServices exactly. A file is bus-free iff it declares at
// least one *Service struct and NONE of its struct types hold an
// eventbus.Bus field. This catches both directions of drift:
//
//   - a bus-free service gaining a bus field (must move OUT of the table
//     and INTO strict enforcement), and
//   - a new bus-free service being added (must be listed here so its
//     exemption is intentional, not accidental).
func TestExpectedBusFreeServicesMatchASTClassification(t *testing.T) {
	t.Parallel()

	fset, serviceFiles := loadServiceFiles(t)
	classifications, _ := classifyServiceFiles(t, fset, serviceFiles)

	derivedBusFree := map[string]struct{}{}
	for base, cls := range classifications {
		if cls.hasServiceStruct && len(cls.busHavingTypes) == 0 {
			derivedBusFree[base] = struct{}{}
		}
	}

	var missingFromTable, staleInTable []string
	for base := range derivedBusFree {
		if _, ok := expectedBusFreeServices[base]; !ok {
			missingFromTable = append(missingFromTable, base)
		}
	}
	for base := range expectedBusFreeServices {
		if _, ok := derivedBusFree[base]; !ok {
			staleInTable = append(staleInTable, base)
		}
	}
	sort.Strings(missingFromTable)
	sort.Strings(staleInTable)

	if len(missingFromTable) > 0 || len(staleInTable) > 0 {
		t.Fatalf(
			"bus-free service classification drifted from expectedBusFreeServices.\n"+
				"  new bus-free services not in the table (add an entry, or wire a bus): %v\n"+
				"  table entries no longer bus-free (now have a bus field → remove from table, enforcement re-engages): %v\n\n"+
				"classification:\n%s",
			missingFromTable, staleInTable, classificationDiagnostics(classifications),
		)
	}

	if len(derivedBusFree) == 0 {
		t.Fatal("AST classified 0 services as bus-free — detection is broken (a bus field test would never re-engage enforcement)")
	}
}

// TestBusHavingAllowlistEntriesAreBusHavingServices keeps the per-method
// allowlist scoped to its purpose: every entry MUST live on a service
// classified bus-having. An entry on a bus-free service is dead weight
// (the whole struct is already exempt) and signals confusion about why
// the method is allowlisted.
func TestBusHavingAllowlistEntriesAreBusHavingServices(t *testing.T) {
	t.Parallel()

	fset, serviceFiles := loadServiceFiles(t)
	classifications, _ := classifyServiceFiles(t, fset, serviceFiles)

	var misplaced []string
	for key := range busHavingMethodAllow {
		cls, ok := classifications[key.file]
		if !ok {
			misplaced = append(misplaced, fmt.Sprintf("%s: file not found among scanned service files", key.file))
			continue
		}
		if len(cls.busHavingTypes) == 0 {
			misplaced = append(misplaced, fmt.Sprintf(
				"%s.%s: file is bus-FREE, so the whole service is already exempt — delete this dead allowlist entry",
				key.file, key.method,
			))
		}
	}
	sort.Strings(misplaced)

	if len(misplaced) > 0 {
		t.Fatalf("busHavingMethodAllow entries must target bus-having services:\n  %s", strings.Join(misplaced, "\n  "))
	}

	if len(busHavingMethodAllow) == 0 {
		t.Fatal("busHavingMethodAllow is empty — if every per-method exemption was removed, simplify the contract; otherwise this is drift")
	}
}

// loadServiceFiles discovers internal/services/*_service.go via the
// canonical walker (rule 23) and returns the shared FileSet plus the
// matched paths.
func loadServiceFiles(t *testing.T) (*token.FileSet, []string) {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	servicesDir := filepath.Join(repoRoot, "internal", "services")

	files := testutil.WalkGoSourceFiles(t, []string{servicesDir}, testutil.WalkOptions{
		IncludeTests: false,
	})
	var serviceFiles []string
	for _, p := range files {
		if strings.HasSuffix(filepath.Base(p), "_service.go") {
			serviceFiles = append(serviceFiles, p)
		}
	}
	if len(serviceFiles) == 0 {
		t.Fatalf("no *_service.go files discovered under %q — walker drift?", servicesDir)
	}
	sort.Strings(serviceFiles)
	return token.NewFileSet(), serviceFiles
}

// classificationDiagnostics renders a stable, per-file summary of the
// AST classification so failures are self-explanatory: each service file
// reports whether it is bus-free or bus-having and which struct types
// carry the bus field.
func classificationDiagnostics(classifications map[string]serviceClassification) string {
	bases := make([]string, 0, len(classifications))
	for base := range classifications {
		bases = append(bases, base)
	}
	sort.Strings(bases)

	var b strings.Builder
	for _, base := range bases {
		cls := classifications[base]
		switch {
		case !cls.hasServiceStruct:
			fmt.Fprintf(&b, "  %s: no *Service struct (helper/DTO file) — not classified\n", base)
		case len(cls.busHavingTypes) == 0:
			fmt.Fprintf(&b, "  %s: bus-FREE (no eventbus.Bus field) — all mutating methods exempt\n", base)
		default:
			types := make([]string, 0, len(cls.busHavingTypes))
			for typeName := range cls.busHavingTypes {
				types = append(types, typeName)
			}
			sort.Strings(types)
			fmt.Fprintf(&b, "  %s: bus-HAVING via %s — mutating methods must publish\n", base, strings.Join(types, ", "))
		}
	}
	return b.String()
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

type receiverMethodKey struct {
	receiverType string
	method       string
}

func collectReceiverMethods(file *ast.File) map[receiverMethodKey]*ast.FuncDecl {
	methods := map[receiverMethodKey]*ast.FuncDecl{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv == nil || fn.Name == nil {
			continue
		}
		receiverType := receiverTypeName(fn.Recv)
		if receiverType == "" {
			continue
		}
		methods[receiverMethodKey{receiverType: receiverType, method: fn.Name.Name}] = fn
	}
	return methods
}

// hasBusEmission reports whether fn contains a recognised publish-shaped call,
// following same-receiver private helper methods transitively. The walker accepts:
//
//   - <recv>.<helperName>(...) where helperName starts with `publish`
//     (lowercase p, e.g. publishBookEvent, publishToBus).
//   - <recv>.<privateHelper>(...) when that helper reaches one of these
//     publish shapes.
//   - <recv>.bus.Publish(...) — the explicit shape that wraps an
//     eventbus.Event.
//   - <anything>.Publish(...) where the receiver chain ends in `bus`
//     (s.bus.Publish, b.Publish on a bus parameter — covers helper
//     functions that take *eventbus.Bus directly).
func hasBusEmission(fn *ast.FuncDecl, methods map[receiverMethodKey]*ast.FuncDecl) bool {
	key := receiverMethodKey{receiverType: receiverTypeName(fn.Recv), method: fn.Name.Name}
	return hasBusEmissionInBody(fn.Body, receiverIdentName(fn.Recv), key.receiverType, methods, map[receiverMethodKey]struct{}{key: {}})
}

func hasBusEmissionInBody(
	body *ast.BlockStmt,
	recvName string,
	receiverType string,
	methods map[receiverMethodKey]*ast.FuncDecl,
	seen map[receiverMethodKey]struct{},
) bool {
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
		// service's receiver ident. Private same-receiver helpers are followed
		// transitively, so validation/event-boundary helpers can keep names
		// that describe their full job rather than pretending to be only
		// publishers.
		if recvName != "" {
			if recvIdent, ok := sel.X.(*ast.Ident); ok && recvIdent.Name == recvName {
				callee := sel.Sel.Name
				if strings.HasPrefix(callee, "publish") {
					found = true
					return false
				}
				if !ast.IsExported(callee) {
					key := receiverMethodKey{receiverType: receiverType, method: callee}
					if helper, ok := methods[key]; ok {
						if _, inProgress := seen[key]; !inProgress {
							nextSeen := copyReceiverMethodSeen(seen)
							nextSeen[key] = struct{}{}
							if hasBusEmissionInBody(helper.Body, receiverIdentName(helper.Recv), receiverTypeName(helper.Recv), methods, nextSeen) {
								found = true
								return false
							}
						}
					}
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

func copyReceiverMethodSeen(seen map[receiverMethodKey]struct{}) map[receiverMethodKey]struct{} {
	out := make(map[receiverMethodKey]struct{}, len(seen))
	for key := range seen {
		out[key] = struct{}{}
	}
	return out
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

func TestHasBusEmissionFollowsPrivateReceiverHelpers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		method string
		source string
		want   bool
	}{
		{
			name:   "private helper publishes transitively",
			method: "Create",
			source: `package x
type LoanService struct{}
func (s *LoanService) Create() { s.createValidated() }
func (s *LoanService) createValidated() { s.publishLoanEvent() }
func (s *LoanService) publishLoanEvent() {}`,
			want: true,
		},
		{
			name:   "private helper cycle without publish is contained",
			method: "Create",
			source: `package x
type LoanService struct{}
func (s *LoanService) Create() { s.first() }
func (s *LoanService) first() { s.second() }
func (s *LoanService) second() { s.first() }`,
			want: false,
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", tc.source, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			methods := collectReceiverMethods(file)
			fn := methods[receiverMethodKey{receiverType: "LoanService", method: tc.method}]
			if fn == nil {
				t.Fatalf("method %s not found in fixture", tc.method)
			}
			if got := hasBusEmission(fn, methods); got != tc.want {
				t.Fatalf("hasBusEmission(%s) = %v, want %v", tc.method, got, tc.want)
			}
		})
	}
}

// TestStructHasBusFieldDetection pins the exact shapes structHasBusField /
// isBusFieldType recognise (and the documented limitations) using inline
// source parsed with go/parser, so the import-local-name resolution and the
// embedded-field handling cannot silently regress. The interface-typed case
// proves the documented blind spot — its containment is the loud drift guard
// in TestExpectedBusFreeServicesMatchASTClassification.
func TestStructHasBusFieldDetection(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		source string
		want   bool
	}{
		{
			name: "direct named pointer field",
			source: `package x
import "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
type S struct { bus *eventbus.Bus }`,
			want: true,
		},
		{
			name: "direct named value field",
			source: `package x
import "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
type S struct { bus eventbus.Bus }`,
			want: true,
		},
		{
			name: "embedded pointer field",
			source: `package x
import "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
type S struct { *eventbus.Bus }`,
			want: true,
		},
		{
			name: "aliased import field",
			source: `package x
import eb "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
type S struct { bus *eb.Bus }`,
			want: true,
		},
		{
			name: "dot-imported bare Bus field",
			source: `package x
import . "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
type S struct { bus *Bus }`,
			want: true,
		},
		{
			name: "non-bus field",
			source: `package x
import "github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
var _ = eventbus.Bus{}
type S struct { name string }`,
			want: false,
		},
		{
			name: "interface-typed field (documented limitation)",
			source: `package x
type Publisher interface { Publish() }
type S struct { bus Publisher }`,
			want: false,
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", tc.source, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			busNames, busDotImported, _ := testutil.ImportLocalNames(file, eventbusImportPath)

			st := findStructType(t, file, "S")
			if got := structHasBusField(st, busNames, busDotImported); got != tc.want {
				t.Fatalf("structHasBusField = %v, want %v", got, tc.want)
			}
		})
	}
}

// findStructType returns the *ast.StructType declared as `type name struct`
// in file, failing the test when it is absent.
func findStructType(t *testing.T, file *ast.File, name string) *ast.StructType {
	t.Helper()

	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name == nil || ts.Name.Name != name {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("type %s is not a struct", name)
			}
			return st
		}
	}
	t.Fatalf("struct type %q not found in fixture", name)
	return nil
}
