package testutil_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestImportLocalNames(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		src        string
		importPath string
		wantNames  map[string]struct{}
		wantDot    bool
		wantImport bool
		useNilFile bool
	}{
		{
			name:       "default fmt import",
			src:        `package p; import "fmt"`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{"fmt": {}},
			wantImport: true,
		},
		{
			name:       "aliased fmt import",
			src:        `package p; import f "fmt"`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{"f": {}},
			wantImport: true,
		},
		{
			name:       "dot fmt import",
			src:        `package p; import . "fmt"`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{},
			wantDot:    true,
			wantImport: true,
		},
		{
			name:       "blank fmt import",
			src:        `package p; import _ "fmt"`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{},
			wantImport: false,
		},
		{
			name:       "no import",
			src:        `package p`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{},
			wantImport: false,
		},
		{
			name: "mix of default aliased dot and blank",
			src: `package p
import (
	"fmt"
	f "fmt"
	. "fmt"
	_ "fmt"
)`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{"fmt": {}, "f": {}},
			wantDot:    true,
			wantImport: true,
		},
		{
			name:       "net/http default",
			src:        `package p; import "net/http"`,
			importPath: "net/http",
			wantNames:  map[string]struct{}{"http": {}},
			wantImport: true,
		},
		{
			name:       "go/ast default",
			src:        `package p; import "go/ast"`,
			importPath: "go/ast",
			wantNames:  map[string]struct{}{"ast": {}},
			wantImport: true,
		},
		{
			name: "unrelated imports only",
			src: `package p
import (
	"fmt"
	"net/http"
)`,
			importPath: "os",
			wantNames:  map[string]struct{}{},
			wantImport: false,
		},
		{
			name:       "nil file",
			importPath: "fmt",
			wantNames:  map[string]struct{}{},
			useNilFile: true,
		},
		{
			name: "two non-default aliases of same path",
			src: `package p
import (
	f "fmt"
	fx "fmt"
)`,
			importPath: "fmt",
			wantNames:  map[string]struct{}{"f": {}, "fx": {}},
			wantImport: true,
		},
		{
			name:       "empty import path",
			src:        `package p; import "fmt"`,
			importPath: "",
			wantNames:  map[string]struct{}{},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var file *ast.File
			if !tc.useNilFile {
				fset := token.NewFileSet()
				parsed, err := parser.ParseFile(fset, "t.go", tc.src, parser.ImportsOnly)
				if err != nil {
					t.Fatalf("parser.ParseFile: %v", err)
				}
				file = parsed
			}

			names, dot, imp := testutil.ImportLocalNames(file, tc.importPath)
			if !reflect.DeepEqual(names, tc.wantNames) {
				t.Errorf("names = %v, want %v", names, tc.wantNames)
			}
			if dot != tc.wantDot {
				t.Errorf("dotImported = %v, want %v", dot, tc.wantDot)
			}
			if imp != tc.wantImport {
				t.Errorf("imported = %v, want %v", imp, tc.wantImport)
			}
		})
	}
}
