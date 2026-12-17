package testutil_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// wholeFileSkipAllowEntry exempts one reviewed-acceptable whole-file skip in a
// contract-test scan loop. The key is the forward-slash repo-relative file path
// plus the 1-based line of the `if` keyword; reason records why the broad skip
// is justified here instead of a narrow (path,func) map or position-range
// exemption. Entries are verified to still point at a real skip (a stale entry
// fails the test) so the list cannot accumulate dead exemptions.
type wholeFileSkipAllowEntry struct {
	file   string
	line   int
	reason string
}

// wholeFileSkipAllowList is the (currently empty) set of reviewed-acceptable
// whole-file skips. Keep it short: a whole-file skip silently hides every FUTURE
// violation added to the skipped file, so the default answer is to narrow the
// exemption — a (path,func) map like stat_before_open_contract_test.go, or a
// token-position range like serializable_tx_contract_test.go — not to allowlist
// the broad skip. A new entry here is a code-review red flag and MUST carry a
// reason.
var wholeFileSkipAllowList = []wholeFileSkipAllowEntry{}

// TestContractTestsDoNotWholeFileSkip is a meta-contract: it scans every
// *contract*test*.go file and fails when a source-scan loop skips an ENTIRE
// file via `if filepath.Base(path) == "foo.go" { continue }` (the `!=`
// only-this-file form and the bare `path == "foo.go"` form included), as well
// as the call-predicate spelling `if strings.HasSuffix(path, "/foo.go") {
// continue }` / `strings.Contains(path, "/foo.go")`. A whole-file skip silently
// exempts every future violation added to that file from the contract it sits
// in — the exact bug class this guard closes.
//
// Detection is structural (go/parser AST + token positions per rule 17; the
// filepath and stdlib path imports resolved via testutil.ImportLocalNames per
// rule 19; walked via testutil.WalkGoSourceFiles per rule 23), never lexical.
// The shape is matched precisely so legitimate neighbours stay quiet:
//   - the body must be exactly one bare `continue` — so a centralization check
//     whose body APPENDS a violation (auth_principal_contract_test.go) or marks
//     a canonical site before continuing (driver_registration_contract_test.go's
//     `foundCanonical = true; continue`) is not matched;
//   - the filename operand must be a string literal or a file-scope string const
//     whose value ends in ".go" — so `rel == "."` and `mode == "bind"` are not
//     matched, while a string-const filename (the historical
//     notificationServiceDefinitionFile shape) IS resolved;
//   - the other operand must be filepath.Base(...) or a bare identifier — so a
//     self-exclusion `== filepath.Base(thisFile)` (the RHS is a call, not a
//     constant) is not matched;
//   - the call-predicate arm matches strings.HasSuffix/strings.Contains over the
//     path against a literal/const that NAMES A SPECIFIC FILE — it must contain
//     '/' and end in ".go" (the idiomatic path-anchored form
//     `strings.HasSuffix(path, "/notification_service.go")`). A bare category
//     suffix carries no separator, so `strings.HasSuffix(name, "_test.go")`,
//     `"_service.go"`, `"_contract_test.go"`, and `".go"` stay unflagged.
//
// Escape hatch: a reviewed-acceptable broad skip may be listed in
// wholeFileSkipAllowList by file:line with a reason. Stale entries (no longer
// pointing at a skip) fail the test, so the list cannot rot. Two shapes remain
// review-enforced (rule 59), NOT AST-matched here: directory skips
// (`strings.Contains(path, "/dir/")`), and the unanchored single-file form
// `strings.HasSuffix(path, "notification_service.go")` (no leading '/'), which
// is left out because it is ambiguous with `_service.go`-style category filters
// — the path-anchored "/foo.go" spelling above is the one mechanically caught.
//
// Enforced by rule #59 in .llm/context.md.
func TestContractTestsDoNotWholeFileSkip(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	for i, entry := range wholeFileSkipAllowList {
		if entry.file == "" || entry.line <= 0 {
			t.Fatalf("wholeFileSkipAllowList entry #%d missing file or line", i)
		}
		if entry.reason == "" {
			t.Fatalf("wholeFileSkipAllowList entry %s:%d missing reason", entry.file, entry.line)
		}
	}
	// allowHits[i] counts how many real skips entry i exempted; an entry that
	// exempts nothing after the scan is stale and fails the test.
	allowHits := make([]int, len(wholeFileSkipAllowList))

	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{IncludeTests: true})

	var violations []string
	for _, path := range files {
		base := filepath.Base(path)
		if !strings.Contains(base, "contract") || !strings.HasSuffix(base, "_test.go") {
			continue
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			t.Fatalf("filepath.Rel(%q, %q): %v", repoRoot, path, err)
		}
		relSlash := filepath.ToSlash(rel)

		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}

		for _, hit := range contractWholeFileSkipViolations(fset, fileAST) {
			if i := wholeFileSkipAllowIndex(relSlash, hit.line); i >= 0 {
				allowHits[i]++
				continue
			}
			violations = append(violations, relSlash+":"+strconv.Itoa(hit.line)+": "+hit.msg)
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"contract-test whole-file skip violations (rule #59):\n%s\n\n"+
				"Fix: narrow the exemption — a (path,func) map (stat_before_open_contract_test.go) "+
				"or a token-position range (serializable_tx_contract_test.go) — instead of skipping "+
				"the whole file. If the broad skip is genuinely correct, add a wholeFileSkipAllowList "+
				"entry with a reason.",
			strings.Join(violations, "\n"))
	}

	var stale []string
	for i, count := range allowHits {
		if count == 0 {
			stale = append(stale, wholeFileSkipAllowList[i].file+":"+strconv.Itoa(wholeFileSkipAllowList[i].line))
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("wholeFileSkipAllowList entries matched no skip (stale — remove or fix the line):\n%s", strings.Join(stale, "\n"))
	}
}

func wholeFileSkipAllowIndex(relSlash string, line int) int {
	for i := range wholeFileSkipAllowList {
		if wholeFileSkipAllowList[i].file == relSlash && wholeFileSkipAllowList[i].line == line {
			return i
		}
	}
	return -1
}

// wholeFileSkipHit is one detected whole-file-skip `if` statement.
type wholeFileSkipHit struct {
	line int
	msg  string
}

// contractWholeFileSkipViolations is the detection seam shared by the
// meta-contract and its unit test (TestContractWholeFileSkipDetector) so the two
// cannot drift. See the test doc for the matched shape and the deliberate
// exclusions.
func contractWholeFileSkipViolations(fset *token.FileSet, file *ast.File) []wholeFileSkipHit {
	filepathNames, filepathDot, _ := testutil.ImportLocalNames(file, "path/filepath")
	// stdlib path.Base yields the same base name as filepath.Base on the
	// forward-slash paths WalkGoSourceFiles emits, so `path.Base(p) == "foo.go"`
	// is an equivalent way to re-introduce a whole-file skip; resolve it too.
	pathNames, pathDot, _ := testutil.ImportLocalNames(file, "path")
	for name := range pathNames {
		filepathNames[name] = struct{}{}
	}
	filepathDot = filepathDot || pathDot
	stringsNames, stringsDot, _ := testutil.ImportLocalNames(file, "strings")
	consts := fileScopeStringConsts(file)

	var out []wholeFileSkipHit
	ast.Inspect(file, func(n ast.Node) bool {
		ifStmt, ok := n.(*ast.IfStmt)
		if !ok || ifStmt.Init != nil || ifStmt.Else != nil {
			return true
		}
		if !bodyIsSingleBareContinue(ifStmt.Body) {
			return true
		}
		switch cond := ifStmt.Cond.(type) {
		case *ast.BinaryExpr:
			if cond.Op != token.EQL && cond.Op != token.NEQ {
				return true
			}
			fileName, matched := matchFileSkipOperands(cond, filepathNames, filepathDot, consts)
			if !matched || !strings.HasSuffix(fileName, ".go") {
				return true
			}
			verb := "skips this whole file"
			if cond.Op == token.NEQ {
				verb = "scans only this file, skipping all others"
			}
			out = append(out, wholeFileSkipHit{
				line: fset.Position(ifStmt.Pos()).Line,
				msg: "whole-file skip in a scan loop (compares against " + strconv.Quote(fileName) +
					" then `continue`) " + verb + "; narrow to a (path,func) map or a token-position-range exemption",
			})
		case *ast.CallExpr:
			// strings.HasSuffix(path, "/foo.go") / strings.Contains(path, "/foo.go")
			// is the most natural alternate spelling of a removed filepath.Base
			// whole-file skip, so it is caught too. The literal must NAME a
			// specific file (contain a path separator and end in ".go"); a bare
			// category suffix like "_test.go", ".go", "_contract_test.go", or
			// "_service.go" has no '/' and stays unflagged so legitimate category
			// filters are not disturbed.
			fn, fileName, matched := matchStringsFileSkipCall(cond, stringsNames, stringsDot, consts)
			if !matched {
				return true
			}
			out = append(out, wholeFileSkipHit{
				line: fset.Position(ifStmt.Pos()).Line,
				msg: "whole-file skip in a scan loop (strings." + fn + " on the path against " +
					strconv.Quote(fileName) + " then `continue`) skips this whole file; narrow to a " +
					"(path,func) map or a token-position-range exemption",
			})
		}
		return true
	})
	return out
}

// matchStringsFileSkipCall returns (funcName, filenameValue, true) when call is
// strings.HasSuffix(<pathOperand>, <lit>) or strings.Contains(<pathOperand>,
// <lit>) — the strings package resolved through its file-local import name(s)
// per rule 19, or a dot import — whose first arg is a path expression and whose
// second arg is a string literal/const that NAMES A SPECIFIC FILE: it must
// contain a path separator and end in ".go". The '/'-anchored requirement is
// what keeps category filters (`strings.HasSuffix(name, "_test.go")`,
// `"_service.go"`, `"_contract_test.go"`, `".go"`) unflagged, since those carry
// no separator. A non-call or non-string second arg yields no match.
func matchStringsFileSkipCall(call *ast.CallExpr, stringsNames map[string]struct{}, stringsDot bool, consts map[string]string) (string, string, bool) {
	if len(call.Args) != 2 {
		return "", "", false
	}
	var fnName string
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || fn.Sel == nil {
			return "", "", false
		}
		if _, bound := stringsNames[pkg.Name]; !bound {
			return "", "", false
		}
		fnName = fn.Sel.Name
	case *ast.Ident:
		if !stringsDot {
			return "", "", false
		}
		fnName = fn.Name
	default:
		return "", "", false
	}
	if fnName != "HasSuffix" && fnName != "Contains" {
		return "", "", false
	}
	if !isStringsPathArg(call.Args[0]) {
		return "", "", false
	}
	fileName := filenameConstValue(call.Args[1], consts)
	if fileName == "" || !strings.Contains(fileName, "/") || !strings.HasSuffix(fileName, ".go") {
		return "", "", false
	}
	return fnName, fileName, true
}

// isStringsPathArg reports whether expr is a plausible "path" first argument to
// strings.HasSuffix/Contains: a bare identifier (the walk var) or
// filepath.ToSlash(...)/filepath.Base(...) (any single-arg selector or ident
// call over an identifier). It is intentionally permissive on the path side —
// the specific-file ".go" literal on the OTHER side is what pins the match.
func isStringsPathArg(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return true
	case *ast.CallExpr:
		if len(e.Args) != 1 {
			return false
		}
		if _, ok := e.Args[0].(*ast.Ident); !ok {
			return false
		}
		switch e.Fun.(type) {
		case *ast.SelectorExpr, *ast.Ident:
			return true
		}
	}
	return false
}

// matchFileSkipOperands returns (filenameValue, true) when one operand of bin is
// a path expression — filepath.Base(...) or a bare identifier (the walk var) —
// and the OTHER is a string literal or file-scope string const. A call-valued
// operand (e.g. filepath.Base(thisFile)) yields no constant value, so a
// self-exclusion never matches.
func matchFileSkipOperands(bin *ast.BinaryExpr, filepathNames map[string]struct{}, filepathDot bool, consts map[string]string) (string, bool) {
	xIsPath := isPathOperand(bin.X, filepathNames, filepathDot)
	yIsPath := isPathOperand(bin.Y, filepathNames, filepathDot)
	xName := filenameConstValue(bin.X, consts)
	yName := filenameConstValue(bin.Y, consts)

	if xIsPath && yName != "" {
		return yName, true
	}
	if yIsPath && xName != "" {
		return xName, true
	}
	return "", false
}

// isPathOperand reports whether expr is filepath.Base(...) / path.Base(...) (the
// filepath and stdlib path packages both resolved through their file-local
// import name(s) per rule 19, or a dot import — the caller merges both name
// sets) or a bare identifier (the scan's path variable). path.Base is included
// because it yields the same base name as filepath.Base on the forward-slash
// paths WalkGoSourceFiles emits, so it is an equivalent whole-file-skip spelling.
func isPathOperand(expr ast.Expr, filepathNames map[string]struct{}, filepathDot bool) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return true
	case *ast.CallExpr:
		if len(e.Args) != 1 {
			return false
		}
		switch fn := e.Fun.(type) {
		case *ast.SelectorExpr:
			pkg, ok := fn.X.(*ast.Ident)
			if !ok || fn.Sel == nil || fn.Sel.Name != "Base" {
				return false
			}
			_, bound := filepathNames[pkg.Name]
			return bound
		case *ast.Ident:
			return filepathDot && fn.Name == "Base"
		}
	}
	return false
}

// filenameConstValue returns the string value of expr when it is a STRING
// literal or an identifier bound to a file-scope string const, else "". A
// call-valued expr returns "" — which is what keeps `== filepath.Base(thisFile)`
// from matching.
func filenameConstValue(expr ast.Expr, consts map[string]string) string {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return ""
		}
		v, err := strconv.Unquote(e.Value)
		if err != nil {
			return ""
		}
		return v
	case *ast.Ident:
		return consts[e.Name]
	}
	return ""
}

// fileScopeStringConsts maps each file-scope `const name = "literal"` (string
// kind) to its value, so a comparison against a named filename const resolves
// (the notificationServiceDefinitionFile shape). Intentionally shallow: no
// cross-file or computed consts (accepted limitation).
func fileScopeStringConsts(file *ast.File) map[string]string {
	out := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				if v, err := strconv.Unquote(lit.Value); err == nil {
					out[name.Name] = v
				}
			}
		}
	}
	return out
}

// bodyIsSingleBareContinue reports whether block is exactly `{ continue }` with
// no label. A labelled continue, a break, a return, an assignment, or any
// multi-statement body (e.g. `foundCanonical = true; continue`) is NOT the
// whole-file-skip shape.
func bodyIsSingleBareContinue(block *ast.BlockStmt) bool {
	if block == nil || len(block.List) != 1 {
		return false
	}
	cont, ok := block.List[0].(*ast.BranchStmt)
	return ok && cont.Tok == token.CONTINUE && cont.Label == nil
}

// TestContractWholeFileSkipDetector exercises contractWholeFileSkipViolations
// against in-memory source so a refactor of the detector cannot silently disarm
// the meta-contract. It pins the positive bypass shapes the guard must catch and
// the legitimate neighbours it must leave alone.
func TestContractWholeFileSkipDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		// POSITIVE — must be flagged.
		{
			name: "filepath.Base equals literal then continue",
			src: `package p
import "path/filepath"
func F(files []string) {
	for _, path := range files {
		if filepath.Base(path) == "pagination.go" {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "filepath.Base not-equal literal then continue (only-this-file)",
			src: `package p
import "path/filepath"
func F(files []string) {
	for _, path := range files {
		if filepath.Base(path) != "auth_service.go" {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "filepath.Base equals named .go const then continue",
			src: `package p
import "path/filepath"
const serviceFile = "notification_service.go"
func F(files []string) {
	for _, path := range files {
		if filepath.Base(path) == serviceFile {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "aliased filepath import still flagged",
			src: `package p
import fp "path/filepath"
func F(files []string) {
	for _, path := range files {
		if fp.Base(path) == "x.go" {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "reversed operand order literal equals base",
			src: `package p
import "path/filepath"
func F(files []string) {
	for _, path := range files {
		if "x.go" == filepath.Base(path) {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "stdlib path.Base equals literal then continue",
			src: `package p
import "path"
func F(files []string) {
	for _, p := range files {
		if path.Base(p) == "notification_service.go" {
			continue
		}
		_ = p
	}
}`,
			want: 1,
		},
		{
			name: "bare walk var equals go filename literal",
			src: `package p
func F(files []string) {
	for _, path := range files {
		if path == "internal/db/foo.go" {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "strings.HasSuffix path-anchored specific file then continue",
			src: `package p
import "strings"
func F(files []string) {
	for _, path := range files {
		if strings.HasSuffix(path, "/notification_service.go") {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "strings.Contains path-anchored specific file then continue",
			src: `package p
import "strings"
func F(files []string) {
	for _, path := range files {
		if strings.Contains(path, "/auth_service.go") {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		{
			name: "strings.HasSuffix over filepath.ToSlash(path) specific file",
			src: `package p
import (
	"path/filepath"
	"strings"
)
func F(files []string) {
	for _, path := range files {
		if strings.HasSuffix(filepath.ToSlash(path), "/pagination.go") {
			continue
		}
		_ = path
	}
}`,
			want: 1,
		},
		// NEGATIVE — must NOT be flagged.
		{
			name: "self-exclusion against filepath.Base(thisFile)",
			src: `package p
import "path/filepath"
func F(files []string, thisFile string) {
	for _, path := range files {
		if filepath.Base(path) == filepath.Base(thisFile) {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "locate one file to scan uses break not continue",
			src: `package p
import "path/filepath"
func F(files []string) string {
	var target string
	for _, p := range files {
		if filepath.Base(p) == "dockerspecs.go" {
			target = p
			break
		}
	}
	return target
}`,
			want: 0,
		},
		{
			name: "centralization check marks canonical site then continues (two-statement body)",
			src: `package p
func F(files []string) {
	const allowedFile = "internal/db/db.go"
	found := false
	for _, rel := range files {
		if rel == allowedFile {
			found = true
			continue
		}
		_ = rel
	}
	_ = found
}`,
			want: 0,
		},
		{
			name: "centralization check appends a violation (not a continue)",
			src: `package p
import "path/filepath"
func F(files []string) {
	var v []string
	for _, path := range files {
		if filepath.Base(path) != "auth_middleware.go" {
			v = append(v, path)
		}
	}
	_ = v
}`,
			want: 0,
		},
		{
			name: "function-level map gated continue is not a filename gate",
			src: `package p
func F(keys []string, allowed map[string]bool) {
	for _, key := range keys {
		if allowed[key] {
			continue
		}
		_ = key
	}
}`,
			want: 0,
		},
		{
			name: "filepath.Base in error formatting is not an if-continue",
			src: `package p
import (
	"fmt"
	"path/filepath"
)
func F(filename string) string {
	return fmt.Sprintf("%s: bad", filepath.Base(filename))
}`,
			want: 0,
		},
		{
			name: "labelled continue is out of scope",
			src: `package p
import "path/filepath"
func F(files []string) {
outer:
	for _, path := range files {
		if filepath.Base(path) == "x.go" {
			continue outer
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "non-go literal on a bare ident is not flagged",
			src: `package p
func F(items []string) {
	for _, name := range items {
		if name == "testdata" {
			continue
		}
		_ = name
	}
}`,
			want: 0,
		},
		{
			name: "strings.HasSuffix category suffix _test.go is a filter not a file skip",
			src: `package p
import "strings"
func F(files []string) {
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "strings.HasSuffix category suffix _service.go is a filter not a file skip",
			src: `package p
import (
	"path/filepath"
	"strings"
)
func F(files []string) {
	for _, path := range files {
		if strings.HasSuffix(filepath.Base(path), "_service.go") {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "strings.HasSuffix unanchored single file (no slash) is review-enforced not AST-matched",
			src: `package p
import "strings"
func F(files []string) {
	for _, path := range files {
		if strings.HasSuffix(path, "notification_service.go") {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "strings.Contains directory skip is review-enforced not AST-matched",
			src: `package p
import "strings"
func F(files []string) {
	for _, path := range files {
		if strings.Contains(path, "/internal/services/eventbus/") {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "strings.HasPrefix on a path is not a HasSuffix/Contains skip",
			src: `package p
import "strings"
func F(files []string) {
	for _, path := range files {
		if strings.HasPrefix(path, "/abs/notification_service.go") {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
		{
			name: "compound OR condition is out of scope",
			src: `package p
func F(files []string) {
	for _, fileName := range files {
		if fileName == "" || fileName == "doc.go" {
			continue
		}
		_ = fileName
	}
}`,
			want: 0,
		},
		{
			name: "if with init clause is out of scope",
			src: `package p
func F(files []string, allow map[string]int) {
	for _, path := range files {
		if i := allow[path]; i >= 0 {
			continue
		}
		_ = path
	}
}`,
			want: 0,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "src.go", tc.src, 0)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			got := contractWholeFileSkipViolations(fset, file)
			if len(got) != tc.want {
				t.Fatalf("contractWholeFileSkipViolations() = %d violations %v, want %d", len(got), got, tc.want)
			}
		})
	}
}

// TestContractWholeFileSkipAllowlistStaleDetection proves the stale-entry guard
// fires: an allowlist entry that matches no live skip must be reported. The
// fixture deliberately contains NO whole-file skip, so a phantom entry is stale
// by construction. (Self-contained: it re-implements the tiny hit-count loop
// rather than mutating the package-level allowlist, mirroring how serializable_tx
// splits its detector unit test from the repo-walk test.)
func TestContractWholeFileSkipAllowlistStaleDetection(t *testing.T) {
	t.Parallel()

	const cleanSrc = `package p
func F(files []string) {
	for _, path := range files {
		_ = path
	}
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "clean_contract_test.go", cleanSrc, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile: %v", err)
	}

	phantom := []wholeFileSkipAllowEntry{
		{file: "clean_contract_test.go", line: 4, reason: "phantom — points at no skip"},
	}
	hits := make([]int, len(phantom))
	for _, hit := range contractWholeFileSkipViolations(fset, file) {
		for i := range phantom {
			if phantom[i].file == "clean_contract_test.go" && phantom[i].line == hit.line {
				hits[i]++
			}
		}
	}

	stale := 0
	for _, c := range hits {
		if c == 0 {
			stale++
		}
	}
	if stale != 1 {
		t.Fatalf("expected 1 stale phantom allowlist entry, got %d", stale)
	}
}
