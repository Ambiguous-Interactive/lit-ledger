package supervisor_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/testutil"
)

// TestHostBindSourceContract is the forever-enforcement layer for the
// post-cutover SUPERVISOR_*_HOST_PATH contract. The Docker-in-Docker
// "bind source path does not exist" failure mode this fix exists to
// prevent reappears the moment any future change:
//
//   - Hardcodes a /var/lib/lit-ledger/* path as the Source of a
//     mount.Mount composite literal in the supervisor packages, OR
//   - Sources defaultServiceSpecs's bind Source from an os.Getenv whose
//     key does NOT end in _HOST_PATH (the env-name suffix is the
//     operator-facing contract that "this is a HOST filesystem path").
//
// Source-level scan via go/parser per CLAUDE.md rule 17.
// Walk via testutil.WalkGoSourceFiles per CLAUDE.md rule 23.
// Import-name resolution via testutil.ImportLocalNames per CLAUDE.md
// rule 19 so an aliased `mount` import (`m "github.com/.../mount"`)
// still trips the contract.
func TestHostBindSourceContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	roots := []string{
		filepath.Join(repoRoot, "internal", "supervisor"),
		filepath.Join(repoRoot, "cmd", "supervisor"),
	}

	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{IncludeTests: false})
	if len(files) == 0 {
		t.Fatalf("no Go files found under %v", roots)
	}

	t.Run("no mount.Mount Source string-literal under /var/lib/lit-ledger", func(t *testing.T) {
		t.Parallel()

		var violations []string
		for _, path := range files {
			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parser.ParseFile(%q): %v", path, err)
			}
			mountNames, _, imported := testutil.ImportLocalNames(fileAST, "github.com/docker/docker/api/types/mount")
			if !imported {
				continue
			}
			ast.Inspect(fileAST, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok || cl.Type == nil {
					return true
				}
				if !isMountMountType(cl.Type, mountNames) {
					return true
				}
				for _, elt := range cl.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || key.Name != "Source" {
						continue
					}
					basicLit, ok := kv.Value.(*ast.BasicLit)
					if !ok || basicLit.Kind != token.STRING {
						continue
					}
					unquoted, err := strconv.Unquote(basicLit.Value)
					if err != nil {
						continue
					}
					if strings.HasPrefix(unquoted, "/var/lib/lit-ledger/") || unquoted == "/var/lib/lit-ledger" {
						pos := fset.Position(basicLit.Pos())
						violations = append(violations,
							pos.String()+": mount.Mount Source = "+strconv.Quote(unquoted)+
								" (a supervisor in-container path; the host docker daemon cannot resolve it). "+
								"Source the bind Source from a SUPERVISOR_*_HOST_PATH env var instead.",
						)
					}
				}
				return true
			})
		}
		if len(violations) > 0 {
			t.Fatalf("supervisor mount.Mount Source contract violated:\n  - %s", strings.Join(violations, "\n  - "))
		}
	})

	t.Run("defaultServiceSpecs bind Source originates from *_HOST_PATH env", func(t *testing.T) {
		t.Parallel()

		// We scan defaultServiceSpecs in dockerspecs.go for every os.Getenv
		// call, and assert that every key argument is a string literal
		// ending in "_HOST_PATH". Anything else (a non-literal computed
		// key, or a literal with a different suffix) is flagged because
		// it violates the operator-facing contract.
		var dockerspecsPath string
		for _, p := range files {
			if filepath.Base(p) == "dockerspecs.go" {
				dockerspecsPath = p
				break
			}
		}
		if dockerspecsPath == "" {
			t.Fatal("could not locate dockerspecs.go in supervisor package")
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, dockerspecsPath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", dockerspecsPath, err)
		}

		osNames, _, imported := testutil.ImportLocalNames(fileAST, "os")
		if !imported {
			t.Fatalf("dockerspecs.go does not import \"os\"; cannot validate env-source contract")
		}

		var fn *ast.FuncDecl
		for _, decl := range fileAST.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Name == nil {
				continue
			}
			if f.Name.Name == "defaultServiceSpecs" {
				fn = f
				break
			}
		}
		if fn == nil || fn.Body == nil {
			t.Fatal("defaultServiceSpecs not found in dockerspecs.go")
		}

		var violations []string
		var found int
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if _, isOS := osNames[pkgIdent.Name]; !isOS {
				return true
			}
			if sel.Sel == nil || sel.Sel.Name != "Getenv" {
				return true
			}
			if len(call.Args) != 1 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				pos := fset.Position(call.Pos())
				violations = append(violations,
					pos.String()+": defaultServiceSpecs has an os.Getenv call whose key is not a string literal; the contract requires *_HOST_PATH literal keys.",
				)
				return true
			}
			key, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			found++
			if !strings.HasSuffix(key, "_HOST_PATH") {
				pos := fset.Position(call.Pos())
				violations = append(violations,
					pos.String()+": defaultServiceSpecs reads "+strconv.Quote(key)+
						" via os.Getenv; the bind-source env contract requires keys ending in _HOST_PATH "+
						"so the operator-facing name signals \"host filesystem path\".",
				)
			}
			return true
		})
		if found == 0 {
			t.Fatal("defaultServiceSpecs has zero os.Getenv calls; the contract expects at least the calibre + ollama HOST_PATH reads")
		}
		if len(violations) > 0 {
			t.Fatalf("defaultServiceSpecs env-source contract violated:\n  - %s", strings.Join(violations, "\n  - "))
		}
	})

	t.Run("every mount.Mount Source has a permitted shape", func(t *testing.T) {
		t.Parallel()

		// Fortification beyond the "no /var/lib/lit-ledger/ string literal"
		// scan above. For every mount.Mount composite literal in the
		// supervisor packages we additionally require that the Source
		// expression matches one of three permitted shapes:
		//
		//   (a) An *ast.Ident bound to a function parameter of the
		//       enclosing FuncDecl (the calibre/ollama spec helpers
		//       receive the host bind path as a parameter).
		//   (b) An *ast.BasicLit string that does NOT start with
		//       "/var/lib/lit-ledger/" (already covered by the first
		//       subtest, but re-asserted for completeness).
		//   (c) A direct call to os.Getenv whose key literal ends in
		//       "_HOST_PATH" (defaultServiceSpecs reads bind sources
		//       this way before validation).
		//
		// Anything else — a package-level var, a fmt.Sprintf with an
		// embedded literal, an os.Getenv with a non-_HOST_PATH key, a
		// computed expression — is flagged because the contract requires
		// the bind source to be auditable at parse time.
		var violations []string
		for _, path := range files {
			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parser.ParseFile(%q): %v", path, err)
			}
			mountNames, _, imported := testutil.ImportLocalNames(fileAST, "github.com/docker/docker/api/types/mount")
			if !imported {
				continue
			}
			osNames, _, _ := testutil.ImportLocalNames(fileAST, "os")

			// Build a per-FuncDecl parameter-name set so we can
			// recognise (a) without fighting Go's resolver. We walk the
			// file once collecting FuncDecl bodies, and for each
			// composite literal we look up the enclosing func by
			// position to fetch its parameter names.
			type fnRange struct {
				start, end token.Pos
				params     map[string]struct{}
			}
			var fns []fnRange
			for _, decl := range fileAST.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				params := map[string]struct{}{}
				if fd.Type != nil && fd.Type.Params != nil {
					for _, field := range fd.Type.Params.List {
						for _, name := range field.Names {
							params[name.Name] = struct{}{}
						}
					}
				}
				fns = append(fns, fnRange{start: fd.Body.Lbrace, end: fd.Body.Rbrace, params: params})
			}
			paramsAt := func(pos token.Pos) map[string]struct{} {
				for _, fn := range fns {
					if pos >= fn.start && pos <= fn.end {
						return fn.params
					}
				}
				return nil
			}

			ast.Inspect(fileAST, func(n ast.Node) bool {
				cl, ok := n.(*ast.CompositeLit)
				if !ok || cl.Type == nil {
					return true
				}
				if !isMountMountType(cl.Type, mountNames) {
					return true
				}
				for _, elt := range cl.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || key.Name != "Source" {
						continue
					}
					pos := fset.Position(kv.Value.Pos())
					switch v := kv.Value.(type) {
					case *ast.Ident:
						params := paramsAt(cl.Pos())
						if _, isParam := params[v.Name]; isParam {
							continue
						}
						violations = append(violations,
							pos.String()+": mount.Mount Source = "+v.Name+
								" — identifier is not a parameter of the enclosing function. "+
								"The bind source must be a function parameter, an os.Getenv(\"*_HOST_PATH\") call, or a string literal not under /var/lib/lit-ledger/.",
						)
					case *ast.BasicLit:
						if v.Kind != token.STRING {
							violations = append(violations,
								pos.String()+": mount.Mount Source = non-string literal; the contract requires a string source.",
							)
							continue
						}
						unquoted, err := strconv.Unquote(v.Value)
						if err != nil {
							continue
						}
						if strings.HasPrefix(unquoted, "/var/lib/lit-ledger/") || unquoted == "/var/lib/lit-ledger" {
							violations = append(violations,
								pos.String()+": mount.Mount Source = "+strconv.Quote(unquoted)+
									" — supervisor in-container path is forbidden.",
							)
						}
					case *ast.CallExpr:
						sel, ok := v.Fun.(*ast.SelectorExpr)
						if !ok {
							violations = append(violations,
								pos.String()+": mount.Mount Source = call to a non-selector func; only os.Getenv(\"*_HOST_PATH\") is permitted as a call expression.",
							)
							continue
						}
						pkgIdent, ok := sel.X.(*ast.Ident)
						if !ok {
							violations = append(violations,
								pos.String()+": mount.Mount Source = call with a non-ident receiver.",
							)
							continue
						}
						if _, isOS := osNames[pkgIdent.Name]; !isOS || sel.Sel == nil || sel.Sel.Name != "Getenv" {
							violations = append(violations,
								pos.String()+": mount.Mount Source = call to "+pkgIdent.Name+"."+sel.Sel.Name+"; only os.Getenv is permitted.",
							)
							continue
						}
						if len(v.Args) != 1 {
							violations = append(violations,
								pos.String()+": mount.Mount Source = os.Getenv with non-one arg.",
							)
							continue
						}
						lit, ok := v.Args[0].(*ast.BasicLit)
						if !ok || lit.Kind != token.STRING {
							violations = append(violations,
								pos.String()+": mount.Mount Source = os.Getenv with a non-literal key; the contract requires a *_HOST_PATH literal key.",
							)
							continue
						}
						key, err := strconv.Unquote(lit.Value)
						if err != nil {
							continue
						}
						if !strings.HasSuffix(key, "_HOST_PATH") {
							violations = append(violations,
								pos.String()+": mount.Mount Source = os.Getenv("+strconv.Quote(key)+
									"); the contract requires keys ending in _HOST_PATH.",
							)
						}
					default:
						violations = append(violations,
							pos.String()+": mount.Mount Source has an unsupported expression shape "+
								(func() string {
									var sb strings.Builder
									_ = ast.Fprint(&sb, fset, kv.Value, nil)
									return sb.String()
								})()+
								" — only function parameters, *_HOST_PATH os.Getenv calls, or non-/var/lib/lit-ledger/ string literals are permitted.",
						)
					}
				}
				return true
			})
		}
		if len(violations) > 0 {
			t.Fatalf("mount.Mount Source shape contract violated:\n  - %s", strings.Join(violations, "\n  - "))
		}
	})
}

// isMountMountType reports whether expr names mount.Mount under any of
// the local import names bound to github.com/docker/docker/api/types/mount.
func isMountMountType(expr ast.Expr, mountNames map[string]struct{}) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Mount" {
		return false
	}
	pkgIdent, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, isMount := mountNames[pkgIdent.Name]
	return isMount
}
