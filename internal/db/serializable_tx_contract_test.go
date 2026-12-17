package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// serializableTxHelperName is the single sanctioned function permitted to open
// a SERIALIZABLE transaction directly; everything inside its FuncDecl is exempt
// from the contract checks below.
const serializableTxHelperName = "runSerializableTxAttempt"

// serializableTxViolations returns, for one parsed file, the SERIALIZABLE
// bypass violations found OUTSIDE the runSerializableTxAttempt FuncDecl, each
// formatted as "file:line: message". It is the single detector seam shared by
// the repo-wide contract test (TestSerializableTransactionsRouteThroughSharedHelper)
// and the detector-logic unit test (TestSerializableTxViolationDetector) so a
// future refactor cannot drift the two apart.
//
// Two signals are flagged (both gated on being outside the helper's position
// range, so the sanctioned begin in runSerializableTxAttempt never trips them):
//
//	(a) any *ast.SelectorExpr whose Sel is LevelSerializable — the clear primary
//	    signal of a raw SERIALIZABLE begin. The constant name is unambiguous, so
//	    matching on Sel.Name alone (no import-alias resolution) is sufficient and
//	    deliberately simple.
//	(b) any *ast.CompositeLit of type sql.TxOptions (database/sql's TxOptions,
//	    qualified by the file-local import name resolved via
//	    testutil.ImportLocalNames per rule 19, or bare TxOptions under a
//	    dot-import) that sets an Isolation field. This catches the value-agnostic
//	    bypasses signal (a) misses: a numeric literal (Isolation: 6, since
//	    LevelSerializable == 6), a const alias (const lvl = sql.LevelSerializable
//	    at file scope, then Isolation: lvl), and options built in a variable
//	    (opts := sql.TxOptions{Isolation: ...}; BeginTx(ctx, &opts)).
//
// The whole file is walked (not just function bodies) so file-scope var/const
// aliasing declarations are in range; the helper is exempted by token-position
// range, not by "which function we are in". Violations are de-duplicated by the
// "file:line" prefix so a single BeginTx(ctx, &sql.TxOptions{Isolation:
// sql.LevelSerializable}) — which trips both signals at overlapping spans — is
// reported once, not twice.
func serializableTxViolations(fset *token.FileSet, file *ast.File) []string {
	helperStart, helperEnd := serializableTxHelperRange(file)
	insideHelper := func(node ast.Node) bool {
		if !helperStart.IsValid() {
			return false
		}
		return node.Pos() >= helperStart && node.Pos() < helperEnd
	}

	sqlNames, sqlDotImported, _ := testutil.ImportLocalNames(file, "database/sql")

	seen := make(map[string]struct{})
	var violations []string
	record := func(pos token.Pos, message string) {
		position := fset.Position(pos)
		// De-duplicate by file:line (NOT by the column-bearing full position or
		// the message): a single raw begin such as
		// BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable}) trips
		// both signals at different columns on the same line, and reporting that
		// one line twice would be confusing. The first signal seen on a line
		// wins; the emitted string still carries the precise column.
		key := position.Filename + ":" + strconv.Itoa(position.Line)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		violations = append(violations, position.String()+": "+message)
	}

	ast.Inspect(file, func(node ast.Node) bool {
		if node == nil {
			return false
		}
		if insideHelper(node) {
			// Skip the entire sanctioned helper subtree.
			return false
		}
		switch typed := node.(type) {
		case *ast.SelectorExpr:
			if typed.Sel != nil && typed.Sel.Name == "LevelSerializable" {
				record(typed.Pos(), "references LevelSerializable directly; route SERIALIZABLE transactions through withSerializableTx")
			}
		case *ast.CompositeLit:
			if isSQLTxOptionsLiteralWithIsolation(typed, sqlNames, sqlDotImported) {
				record(typed.Pos(), "sets sql.TxOptions.Isolation outside "+serializableTxHelperName+"; route SERIALIZABLE transactions through withSerializableTx")
			}
		}
		return true
	})
	return violations
}

// serializableTxHelperRange returns the [Pos, End) token range of the
// runSerializableTxAttempt FuncDecl in file, or (NoPos, NoPos) if it is not
// declared here. Callers treat any node whose Pos falls in [Pos, End) as exempt.
func serializableTxHelperRange(file *ast.File) (token.Pos, token.Pos) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != serializableTxHelperName {
			continue
		}
		return fn.Pos(), fn.End()
	}
	return token.NoPos, token.NoPos
}

// isSQLTxOptionsLiteralWithIsolation reports whether lit is a composite literal
// of database/sql's TxOptions (qualified by one of sqlNames, e.g. sql.TxOptions
// / s.TxOptions, or bare TxOptions when database/sql is dot-imported) that sets
// an Isolation field. The type check is what keeps the contract free of false
// positives: an unrelated struct that merely happens to carry an Isolation field
// is never flagged.
func isSQLTxOptionsLiteralWithIsolation(lit *ast.CompositeLit, sqlNames map[string]struct{}, sqlDotImported bool) bool {
	if lit == nil || !isSQLTxOptionsType(lit.Type, sqlNames, sqlDotImported) {
		return false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Isolation" {
			return true
		}
	}
	return false
}

// isSQLTxOptionsType reports whether expr names database/sql's TxOptions: either
// a qualified pkg.TxOptions whose qualifier is a local name bound to
// database/sql, or a bare TxOptions ident when database/sql is dot-imported.
func isSQLTxOptionsType(expr ast.Expr, sqlNames map[string]struct{}, sqlDotImported bool) bool {
	switch typed := expr.(type) {
	case *ast.SelectorExpr:
		if typed.Sel == nil || typed.Sel.Name != "TxOptions" {
			return false
		}
		qualifier, ok := typed.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, matches := sqlNames[qualifier.Name]
		return matches
	case *ast.Ident:
		return sqlDotImported && typed.Name == "TxOptions"
	default:
		return false
	}
}

// TestSerializableTransactionsRouteThroughSharedHelper enforces that no
// non-test code in internal/db opens a SERIALIZABLE transaction directly:
// every begin→work→commit cycle must flow through the shared
// withSerializableTx/runSerializableTxAttempt helper so Postgres
// serialization failures (SQLSTATE 40001 — usually surfaced at COMMIT) are
// transparently retried. A raw BeginTx(..., LevelSerializable) would
// reintroduce the spurious-500 class this helper exists to close.
//
// The check is structural and runs serializableTxViolations over every non-test
// .go file under internal/db (walked via testutil.WalkGoSourceFiles per rule
// 23). Anything inside the runSerializableTxAttempt FuncDecl is exempt by token
// position; everywhere else two signals fail the contract: (a) a direct
// LevelSerializable selector reference, and (b) a sql.TxOptions composite
// literal that sets Isolation (regardless of the assigned value, so the
// numeric-literal, const-alias, and var-built-options bypasses are all caught).
// runSerializableTxAttempt itself must exist somewhere in the walked files (a
// rename would otherwise silently disable the invariant).
//
// Genuinely out of scope (no realistic in-tree path, intentionally not chased):
// an Isolation set via reflection or a non-constant computed value that is not
// the named constant. A plain field assignment (opts.Isolation =
// sql.LevelSerializable) needs no special handling — its RHS is itself a
// LevelSerializable selector caught by signal (a).
func TestSerializableTransactionsRouteThroughSharedHelper(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})

	fset := token.NewFileSet()
	var (
		violations            []string
		foundSanctionedHelper bool
	)
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		if start, _ := serializableTxHelperRange(file); start.IsValid() {
			foundSanctionedHelper = true
		}
		violations = append(violations, serializableTxViolations(fset, file)...)
	}

	if !foundSanctionedHelper {
		t.Fatalf("%s must exist in internal/db: the SERIALIZABLE-transaction invariant is anchored on this function name, so a rename would silently disable the check", serializableTxHelperName)
	}
	if len(violations) > 0 {
		t.Fatalf("SERIALIZABLE transactions must run through the shared withSerializableTx retry helper, not a raw BeginTx(..., LevelSerializable):\n%s", strings.Join(violations, "\n"))
	}
}

// TestSerializableTxViolationDetector proves serializableTxViolations behaves as
// designed against in-memory source strings (per rule 19, the contract carries
// its own unit coverage so a refactor of the detector cannot silently disarm the
// contract). It asserts exact violation counts for both the bypasses the
// detector must close and the shapes it must leave alone — in particular that
// the sql.TxOptions type check, not a bare Isolation key, is what gates signal
// (b), so an unrelated struct with an Isolation field is never flagged.
func TestSerializableTxViolationDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		// src is a complete Go source file parsed by the SAME detector the
		// contract test uses.
		src string
		// wantCount is the exact number of violations serializableTxViolations
		// must return for src.
		wantCount int
	}{
		// POSITIVE: each of these MUST be flagged.
		{
			name: "direct sql.TxOptions composite with LevelSerializable",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"func f(ctx context.Context, db *sql.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})\n" +
				"}\n",
			// Deduped to one line: the literal trips both signal (a)
			// (LevelSerializable selector) and signal (b) (TxOptions+Isolation)
			// at overlapping spans.
			wantCount: 1,
		},
		{
			name: "numeric isolation literal bypass",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"func f(ctx context.Context, db *sql.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, &sql.TxOptions{Isolation: 6})\n" +
				"}\n",
			wantCount: 1,
		},
		{
			name: "file-scope const alias bypass",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"const lvl = sql.LevelSerializable\n" +
				"func f(ctx context.Context, db *sql.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, &sql.TxOptions{Isolation: lvl})\n" +
				"}\n",
			// const declaration: LevelSerializable selector (a) at file scope.
			// BeginTx site: TxOptions{Isolation: lvl} (b). Two distinct lines.
			wantCount: 2,
		},
		{
			name: "options built in a variable bypass",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"func f(ctx context.Context, db *sql.DB) {\n" +
				"\topts := sql.TxOptions{Isolation: sql.LevelSerializable}\n" +
				"\t_, _ = db.BeginTx(ctx, &opts)\n" +
				"}\n",
			wantCount: 1,
		},
		{
			name: "bare LevelSerializable reference",
			src: "package x\n" +
				"import \"database/sql\"\n" +
				"func f() {\n" +
				"\t_ = sql.LevelSerializable\n" +
				"}\n",
			wantCount: 1,
		},
		{
			name: "aliased sql import bypass",
			src: "package x\n" +
				"import (\n\t\"context\"\n\ts \"database/sql\"\n)\n" +
				"func f(ctx context.Context, db *s.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, &s.TxOptions{Isolation: s.LevelSerializable})\n" +
				"}\n",
			wantCount: 1,
		},
		// NEGATIVE: each of these MUST NOT be flagged.
		{
			name: "BeginTx with nil options",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"func f(ctx context.Context, db *sql.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, nil)\n" +
				"}\n",
			wantCount: 0,
		},
		{
			name: "read-only TxOptions without Isolation",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"func f(ctx context.Context, db *sql.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})\n" +
				"}\n",
			wantCount: 0,
		},
		{
			name: "sanctioned helper body is exempt",
			src: "package x\n" +
				"import (\n\t\"context\"\n\t\"database/sql\"\n)\n" +
				"func runSerializableTxAttempt(ctx context.Context, db *sql.DB) {\n" +
				"\t_, _ = db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})\n" +
				"}\n",
			wantCount: 0,
		},
		{
			name: "unrelated struct with Isolation field is not flagged",
			src: "package x\n" +
				"type Foo struct{ Isolation int }\n" +
				"func f() {\n" +
				"\t_ = Foo{Isolation: 6}\n" +
				"}\n",
			wantCount: 0,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "src.go", tc.src, 0)
			if err != nil {
				t.Fatalf("ParseFile: %v", err)
			}
			got := serializableTxViolations(fset, file)
			if len(got) != tc.wantCount {
				t.Fatalf("serializableTxViolations() returned %d violations, want %d:\n%s",
					len(got), tc.wantCount, strings.Join(got, "\n"))
			}
		})
	}
}
