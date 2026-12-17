package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRecommendationEngineUsesWindowedPaginationGuard(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	apiDir := filepath.Dir(thisFile)
	targetFile := filepath.Join(apiDir, "recommendation_engine.go")

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, targetFile, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", targetFile, err)
	}

	// Only handlers that accept offset-based pagination and over-fetch through
	// the recommendation engine require the windowed-pagination guard.
	required := map[string]struct {
		windowedCalled bool
		directCalled   bool
	}{
		"Recommend":      {},
		"DiscoverAwards": {},
	}

	cached := struct {
		windowedCalled bool
		directCalled   bool
		paginateCalled bool
	}{}

	hasLegacyBoundedFetchLimit := false

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			continue
		}

		if fn.Name.Name == "boundedFetchLimit" {
			hasLegacyBoundedFetchLimit = true
		}

		if fn.Name.Name == "GetCachedRecommendations" && fn.Body != nil {
			cached.windowedCalled = blockCallsFunction(fn.Body, "parseWindowedPagination")
			cached.directCalled = blockCallsFunction(fn.Body, "parsePagination")
			cached.paginateCalled = blockCallsFunction(fn.Body, "paginateSlice")
		}

		state, tracked := required[fn.Name.Name]
		if !tracked || fn.Body == nil {
			continue
		}

		state.windowedCalled = blockCallsFunction(fn.Body, "parseWindowedPagination")
		state.directCalled = blockCallsFunction(fn.Body, "parsePagination")
		required[fn.Name.Name] = state
	}

	if hasLegacyBoundedFetchLimit {
		t.Fatal("recommendation_engine.go must not define boundedFetchLimit; use parseWindowedPagination instead")
	}

	for fnName, state := range required {
		if !state.windowedCalled {
			t.Fatalf("%s must call parseWindowedPagination to enforce bounded pagination semantics", fnName)
		}
		if state.directCalled {
			t.Fatalf("%s must not call parsePagination directly; use parseWindowedPagination", fnName)
		}
	}

	if cached.windowedCalled {
		t.Fatal("GetCachedRecommendations must not call parseWindowedPagination when backend pagination is available")
	}
	if !cached.directCalled {
		t.Fatal("GetCachedRecommendations must call parsePagination to support limit/offset query inputs")
	}
	if cached.paginateCalled {
		t.Fatal("GetCachedRecommendations must not call paginateSlice; pagination should happen in the repository query")
	}
}

func blockCallsFunction(body *ast.BlockStmt, functionName string) bool {
	called := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}

		ident, ok := call.Fun.(*ast.Ident)
		if ok && ident.Name == functionName {
			called = true
			return false
		}

		return true
	})

	return called
}
