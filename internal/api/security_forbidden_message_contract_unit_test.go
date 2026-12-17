package api

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestForbiddenMessageViolationsHandlesImportShapes drives the shared
// forbiddenMessageViolations walker against synthetic source covering
// every import-shape-of-net/http the contract must accept (default,
// alias, dot) plus the literal-403 fallback. Without this, an aliased
// or dot-imported net/http would silently bypass the contract scan.
func TestForbiddenMessageViolationsHandlesImportShapes(t *testing.T) {
	t.Parallel()

	body := `
type errResp struct {
	Error struct{ Message string }
}

type ctx struct{}

func (ctx) JSON(status int, body any) error { return nil }
`

	build := func(importSpec, funcBody string) string {
		var importBlock string
		if importSpec != "" {
			importBlock = "import " + importSpec + "\n"
		}
		return "package sample\n" + importBlock + body + "\n" + funcBody + "\n"
	}

	cases := []struct {
		name      string
		src       string
		wantFound int
		wantFail  string
	}{
		{
			name:      "default http import, forbidden message ok",
			src:       build(`"net/http"`, `func h(c ctx) { c.JSON(http.StatusForbidden, errResp{Error: struct{ Message string }{Message: "forbidden"}}) }`),
			wantFound: 1,
		},
		{
			name:      "aliased http import, forbidden message ok",
			src:       build(`h "net/http"`, `func handler(c ctx) { c.JSON(h.StatusForbidden, errResp{Error: struct{ Message string }{Message: "forbidden"}}) }`),
			wantFound: 1,
		},
		{
			name:      "aliased http import, bad message fails",
			src:       build(`h "net/http"`, `func handler(c ctx) { c.JSON(h.StatusForbidden, errResp{Error: struct{ Message string }{Message: "bad"}}) }`),
			wantFound: 1,
			wantFail:  `= "bad", want "forbidden"`,
		},
		{
			name:      "dot http import, bare StatusForbidden ok",
			src:       build(`. "net/http"`, `func h(c ctx) { c.JSON(StatusForbidden, errResp{Error: struct{ Message string }{Message: "forbidden"}}) }`),
			wantFound: 1,
		},
		{
			name:      "literal 403 with bad message fails",
			src:       build("", `func h(c ctx) { c.JSON(403, errResp{Error: struct{ Message string }{Message: "bad"}}) }`),
			wantFound: 1,
			wantFail:  `= "bad", want "forbidden"`,
		},
		{
			name:      "default http import with bad message fails",
			src:       build(`"net/http"`, `func h(c ctx) { c.JSON(http.StatusForbidden, errResp{Error: struct{ Message string }{Message: "bad"}}) }`),
			wantFound: 1,
			wantFail:  `= "bad", want "forbidden"`,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "sample.go", tc.src, 0)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v\n---\n%s", err, tc.src)
			}

			found, failure := forbiddenMessageViolations(fset, file, "sample.go")
			if found != tc.wantFound {
				t.Errorf("found = %d, want %d", found, tc.wantFound)
			}
			if tc.wantFail == "" {
				if failure != "" {
					t.Errorf("unexpected failure: %s", failure)
				}
				return
			}
			if !strings.Contains(failure, tc.wantFail) {
				t.Errorf("failure = %q, want substring %q", failure, tc.wantFail)
			}
		})
	}
}
