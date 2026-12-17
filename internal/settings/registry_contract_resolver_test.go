package settings_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// constResolver is the two-pass AST scan that powers identifier-key
// resolution in the registry contract test. Pass 1 walks every
// production Go file, indexing string-valued `const` declarations by
// (package import path, ident name) AND by package directory so the
// resolver can answer two questions:
//
//  1. "given this *ast.Ident X in file F, what literal does X bind to
//     in F's package?" — answered via byDir.
//  2. "given this *ast.SelectorExpr P.X in file F, what literal does X
//     bind to in package P?" — answered via byImportPath after
//     translating F's imports through testutil.ImportLocalNames.
//
// Pass 2 (the call-site walker) then resolves identifier-keyed config
// calls into the literal app_config keys they reference. Failures are
// soft: they emit a warning so future authors see the gap, rather than
// failing the whole contract test on resolution heuristics that may
// not handle every Go corner case.
type constResolver struct {
	// byDir maps a package directory absolute path to (ident → literal).
	// We key by directory rather than declared package name because the
	// parser exposes the declaring file's directory cheaply, while
	// determining a package's canonical name (especially for vendored
	// imports or packages whose name differs from the directory) would
	// require resolving the build context.
	byDir map[string]map[string]string

	// byImportPath maps a fully-qualified module import path to (ident
	// → literal). Populated by translating directory paths to import
	// paths via the module path prefix.
	byImportPath map[string]map[string]string

	// dirToImportPath records the import path each scanned directory
	// represents, so byDir lookups can be cross-checked against
	// byImportPath without re-deriving the path.
	dirToImportPath map[string]string

	// warnings accumulates "identifier reached but could not be
	// resolved" notes. The contract test surfaces these via t.Logf.
	warnings []string
}

// newConstResolver scans roots for *.go files (including _test.go
// files, because tests sometimes pin app_config key constants alongside
// production callers) and builds the resolver. modulePath is the Go
// module path used to translate directory → import path.
func newConstResolver(t *testing.T, roots []string, modulePath, repoRoot string) *constResolver {
	t.Helper()
	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{IncludeTests: true})
	r := &constResolver{
		byDir:           map[string]map[string]string{},
		byImportPath:    map[string]map[string]string{},
		dirToImportPath: map[string]string{},
	}
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		dir := filepath.Dir(path)
		importPath := r.deriveImportPath(repoRoot, modulePath, dir)
		r.dirToImportPath[dir] = importPath

		dirMap, ok := r.byDir[dir]
		if !ok {
			dirMap = map[string]string{}
			r.byDir[dir] = dirMap
		}
		ipMap, ok := r.byImportPath[importPath]
		if !ok {
			ipMap = map[string]string{}
			r.byImportPath[importPath] = ipMap
		}

		for _, decl := range fileAST.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, ident := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if lit, ok := basicStringLiteral(vs.Values[i]); ok {
						dirMap[ident.Name] = lit
						ipMap[ident.Name] = lit
					}
				}
			}
		}
	}
	return r
}

// deriveImportPath converts an absolute directory path to its module-
// qualified import path. Returns "" if dir is outside repoRoot, in
// which case the caller treats the directory as the lookup key.
func (r *constResolver) deriveImportPath(repoRoot, modulePath, dir string) string {
	if !pathutil.HasPathPrefix(dir, repoRoot) {
		return ""
	}
	rel, err := filepath.Rel(repoRoot, dir)
	if err != nil {
		return ""
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		return modulePath
	}
	return modulePath + "/" + rel
}

func TestConstResolverDeriveImportPathRejectsSiblingPrefix(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	repoRoot := filepath.Join(root, "repo")
	sibling := filepath.Join(root, "repo_extra", "internal", "settings")

	resolver := &constResolver{}
	if got := resolver.deriveImportPath(repoRoot, "github.com/example/repo", sibling); got != "" {
		t.Fatalf("deriveImportPath sibling = %q, want empty", got)
	}
	if got := resolver.deriveImportPath(repoRoot, "github.com/example/repo", filepath.Join(repoRoot, "internal", "settings")); got != "github.com/example/repo/internal/settings" {
		t.Fatalf("deriveImportPath child = %q, want module child import path", got)
	}
}

// resolveIdent looks up bareIdent in the same package as fileDir.
// Returns ("", false) when the ident is not a string-valued const in
// that package. Resolution failures are recorded as warnings.
func (r *constResolver) resolveIdent(fileDir, identName, fileForWarn string, lineForWarn int) (string, bool) {
	if dirMap, ok := r.byDir[fileDir]; ok {
		if lit, ok := dirMap[identName]; ok {
			return lit, true
		}
	}
	r.warn(fileForWarn, lineForWarn, identName, "no string-valued const found in same package")
	return "", false
}

// resolveSelector looks up sel of the form pkgIdent.Name. file is the
// file that contains the selector — used to translate pkgIdent to its
// import path via the file's imports.
func (r *constResolver) resolveSelector(file *ast.File, sel *ast.SelectorExpr, fileForWarn string, lineForWarn int) (string, bool) {
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	importPath := r.importPathForLocalName(file, pkgIdent.Name, fileForWarn, lineForWarn)
	if importPath == "" {
		r.warn(fileForWarn, lineForWarn, pkgIdent.Name+"."+sel.Sel.Name, "could not resolve import path for local name "+strconv.Quote(pkgIdent.Name))
		return "", false
	}
	ipMap, ok := r.byImportPath[importPath]
	if !ok {
		r.warn(fileForWarn, lineForWarn, pkgIdent.Name+"."+sel.Sel.Name, "no consts indexed for import path "+strconv.Quote(importPath))
		return "", false
	}
	lit, ok := ipMap[sel.Sel.Name]
	if !ok {
		r.warn(fileForWarn, lineForWarn, pkgIdent.Name+"."+sel.Sel.Name, "ident not a string-valued const in package "+strconv.Quote(importPath))
		return "", false
	}
	return lit, true
}

// importPathForLocalName scans file's imports and returns the import
// path bound to localName. Delegates the local-name → import-path
// mapping to testutil.ImportLocalNames (rule #23: prefer canonical
// helpers over re-implementations). Dot-imported packages are
// intentionally NOT auto-resolved — a dot-imported `Foo` parses as
// *ast.Ident in the call site, never *ast.SelectorExpr, so the
// selector resolver would never reach this code path for a dot
// import. We still emit a soft warning when we encounter one so a
// future maintainer who adds dot-import support sees the gap.
func (r *constResolver) importPathForLocalName(file *ast.File, localName, fileForWarn string, lineForWarn int) string {
	if file == nil {
		return ""
	}
	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		names, dotImported, _ := testutil.ImportLocalNames(file, path)
		if dotImported {
			r.warn(fileForWarn, lineForWarn, localName,
				"package "+strconv.Quote(path)+" is dot-imported; selector resolution skips dot imports (idents on a dot-imported pkg parse as *ast.Ident, not *ast.SelectorExpr — extend resolver if this becomes a real pattern)")
			continue
		}
		if _, ok := names[localName]; ok {
			return path
		}
	}
	return ""
}

func (r *constResolver) warn(file string, line int, ident, reason string) {
	r.warnings = append(r.warnings,
		"identifier "+strconv.Quote(ident)+" at "+file+":"+strconv.Itoa(line)+" not resolved: "+reason,
	)
}

// extractKeysWithResolver returns every app_config key reachable from
// keyArg, resolving named constants via the same-package or imported-
// package indices. Returns the resolved literals in declaration order.
func extractKeysWithResolver(
	method string,
	keyArg ast.Expr,
	resolver *constResolver,
	file *ast.File,
	fileDir, fileForWarn string,
	lineForWarn int,
) []string {
	if method == "SetMany" {
		composite, ok := keyArg.(*ast.CompositeLit)
		if !ok {
			return nil
		}
		var out []string
		for _, elt := range composite.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			if lit, ok := resolveStringExpr(kv.Key, resolver, file, fileDir, fileForWarn, lineForWarn); ok {
				out = append(out, lit)
			}
		}
		return out
	}
	if lit, ok := resolveStringExpr(keyArg, resolver, file, fileDir, fileForWarn, lineForWarn); ok {
		return []string{lit}
	}
	return nil
}

// resolveStringExpr handles three node shapes: *ast.BasicLit (literal
// string), *ast.Ident (same-package const), and *ast.SelectorExpr
// (imported-package const). Anything else degrades to (_, false).
func resolveStringExpr(
	expr ast.Expr,
	resolver *constResolver,
	file *ast.File,
	fileDir, fileForWarn string,
	lineForWarn int,
) (string, bool) {
	if expr == nil {
		return "", false
	}
	if paren, ok := expr.(*ast.ParenExpr); ok {
		return resolveStringExpr(paren.X, resolver, file, fileDir, fileForWarn, lineForWarn)
	}
	if lit, ok := basicStringLiteral(expr); ok {
		return lit, true
	}
	if resolver == nil {
		return "", false
	}
	switch v := expr.(type) {
	case *ast.Ident:
		return resolver.resolveIdent(fileDir, v.Name, fileForWarn, lineForWarn)
	case *ast.SelectorExpr:
		return resolver.resolveSelector(file, v, fileForWarn, lineForWarn)
	}
	return "", false
}

// scanForCredentialShapedConsts walks every string-valued const whose
// ident name suffix matches Key|Config|ConfigKey|Configuration (case-
// insensitive) and returns the literal values it found. The contract
// test cross-references each against settings.All() to surface
// candidate keys missed by the call-site walker — a soft secondary
// invariant that catches cases where an app_config key is used only
// transitively (e.g. as a map argument to a helper).
func scanForCredentialShapedConsts(t *testing.T, roots []string) map[string]string {
	t.Helper()
	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{IncludeTests: false})
	out := map[string]string{}
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		_ = fset
		for _, decl := range fileAST.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, ident := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					if !hasKeyShapedSuffix(ident.Name) {
						continue
					}
					lit, ok := basicStringLiteral(vs.Values[i])
					if !ok {
						continue
					}
					out[ident.Name] = lit
				}
			}
		}
	}
	return out
}

// hasKeyShapedSuffix reports whether ident's name ends in a substring
// the heuristic treats as "this const probably names an app_config
// row key": Key, Config, ConfigKey, Configuration. Match is case-
// insensitive.
func hasKeyShapedSuffix(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{"configkey", "configuration", "config", "key"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}
