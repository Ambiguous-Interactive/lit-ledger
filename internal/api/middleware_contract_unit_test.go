package api

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestMiddlewareMessageSprintViolation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		src     string
		wantHit bool
	}{
		{
			name: "default fmt import flags fmt.Sprint he.Message",
			src: `package sample
import "fmt"

type httpErr struct{ Message string }

func h(he httpErr) string { return fmt.Sprint(he.Message) }
`,
			wantHit: true,
		},
		{
			name: "aliased fmt import flags alias.Sprint he.Message",
			src: `package sample
import f "fmt"

type httpErr struct{ Message string }

func h(he httpErr) string { return f.Sprint(he.Message) }
`,
			wantHit: true,
		},
		{
			name: "dot fmt import flags bare Sprint he.Message",
			src: `package sample
import . "fmt"

type httpErr struct{ Message string }

func h(he httpErr) string { return Sprint(he.Message) }
`,
			wantHit: true,
		},
		{
			name: "fmt.Sprint of unrelated selector passes",
			src: `package sample
import "fmt"

type svc struct{ Name string }

func h(s svc) string { return fmt.Sprint(s.Name) }
`,
			wantHit: false,
		},
		{
			name: "user-defined Sprint method with .Message passes",
			src: `package sample

type printer struct{}

func (printer) Sprint(v any) string { return "" }

type httpErr struct{ Message string }

func h(he httpErr) string {
	var p printer
	return p.Sprint(he.Message)
}
`,
			wantHit: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "sample.go", tc.src, 0)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}

			got := middlewareMessageSprintViolation(fset, file)
			if tc.wantHit && got == "" {
				t.Errorf("expected a violation, got none")
			}
			if !tc.wantHit && got != "" {
				t.Errorf("unexpected violation: %s", got)
			}
			if tc.wantHit && !strings.Contains(got, "fmt.Sprint") {
				t.Errorf("diagnostic missing fmt.Sprint hint: %q", got)
			}
		})
	}
}
