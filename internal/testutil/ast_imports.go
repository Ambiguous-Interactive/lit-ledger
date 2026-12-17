package testutil

import (
	"go/ast"
	"path"
	"strconv"
)

// ImportLocalNames returns the set of local identifiers under which
// importPath is reachable in file, plus flags for dot- and any-import
// status.
//
//	names       — local idents bound to importPath
//	              (`import "fmt"`→{"fmt"}, `f "fmt"`→{"f"}, both shapes
//	              combined if both appear)
//	dotImported — true iff any `. "importPath"` import appears
//	imported    — true iff any non-blank import of importPath appears
//
// Blank imports (`_ "pkg"`) are excluded: the package is only
// side-effect-initialized, not callable by name.
//
// importPath must be the *non-empty* unquoted canonical path
// ("fmt", "net/http"). When file has no explicit alias,
// ImportLocalNames defaults to the last path segment ("fmt" for
// "fmt", "http" for "net/http", "ast" for "go/ast"). The helper is
// reliable only for packages whose declared name equals the final
// path segment (all Go stdlib packages qualify); for third-party
// packages whose declared name differs from the path tail, callers
// must ensure the source under scan uses an explicit alias.
func ImportLocalNames(file *ast.File, importPath string) (names map[string]struct{}, dotImported bool, imported bool) {
	names = map[string]struct{}{}
	if file == nil {
		return names, false, false
	}
	if importPath == "" {
		return names, false, false
	}

	defaultName := path.Base(importPath)

	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		unquoted, err := strconv.Unquote(imp.Path.Value)
		if err != nil || unquoted != importPath {
			continue
		}

		if imp.Name == nil {
			names[defaultName] = struct{}{}
			imported = true
			continue
		}

		switch imp.Name.Name {
		case "_":
			// Blank import: not reachable by name.
			continue
		case ".":
			dotImported = true
			imported = true
		default:
			names[imp.Name.Name] = struct{}{}
			imported = true
		}
	}

	return names, dotImported, imported
}
