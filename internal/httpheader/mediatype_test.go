package httpheader_test

import (
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/httpheader"
)

func TestMediaTypeEqual(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		headerValue string
		want        string
		expect      bool
	}{
		{name: "exact match", headerValue: "text/event-stream", want: "text/event-stream", expect: true},
		{name: "charset param", headerValue: "text/event-stream; charset=utf-8", want: "text/event-stream", expect: true},
		{name: "multiple params", headerValue: "multipart/form-data; boundary=x; charset=utf-8", want: "multipart/form-data", expect: true},
		{name: "uppercase header", headerValue: "TEXT/EVENT-STREAM", want: "text/event-stream", expect: true},
		{name: "mixed-case header", headerValue: "Text/Event-Stream; Charset=UTF-8", want: "text/event-stream", expect: true},
		{name: "uppercase want", headerValue: "application/json", want: "APPLICATION/JSON", expect: true},
		{name: "mixed-case want", headerValue: "application/json", want: "Application/Json", expect: true},
		{name: "leading whitespace header", headerValue: "  application/json", want: "application/json", expect: true},
		{name: "trailing whitespace header", headerValue: "application/json   ", want: "application/json", expect: true},
		{name: "whitespace around want", headerValue: "application/json", want: "  application/json  ", expect: true},
		{name: "want carries param", headerValue: "application/json", want: "application/json; charset=utf-8", expect: true},
		{name: "both sides carry params", headerValue: "application/json; charset=utf-8", want: "application/json; boundary=x", expect: true},
		{name: "malformed param falls back to base", headerValue: "text/event-stream; charset", want: "text/event-stream", expect: true},
		{name: "malformed empty param name falls back to base", headerValue: "text/event-stream; =", want: "text/event-stream", expect: true},
		{name: "want malformed param falls back to base", headerValue: "text/event-stream", want: "text/event-stream; charset", expect: true},
		{name: "empty header", headerValue: "", want: "application/json", expect: false},
		{name: "whitespace-only header", headerValue: "   ", want: "application/json", expect: false},
		{name: "malformed trailing slash", headerValue: "text/", want: "text/event-stream", expect: false},
		{name: "malformed semicolons", headerValue: ";;;", want: "application/json", expect: false},
		{name: "mismatch", headerValue: "text/plain", want: "text/event-stream", expect: false},
		{name: "mismatch with params", headerValue: "application/xml; charset=utf-8", want: "application/json", expect: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := httpheader.MediaTypeEqual(tc.headerValue, tc.want); got != tc.expect {
				t.Fatalf("MediaTypeEqual(%q, %q) = %v, want %v", tc.headerValue, tc.want, got, tc.expect)
			}
		})
	}
}

// FuzzMediaTypeEqual asserts the pure-function invariants that must hold
// for arbitrary input: MediaTypeEqual never panics and is symmetric
// (MediaTypeEqual(a, b) == MediaTypeEqual(b, a)). The seed corpus covers
// valid, parameterised, malformed, empty, and unicode shapes.
func FuzzMediaTypeEqual(f *testing.F) {
	seeds := []struct{ a, b string }{
		{"application/json", "application/json"},
		{"application/json; charset=utf-8", "application/json"},
		{"text/event-stream", "text/event-stream; charset=utf-8"},
		{"text/event-stream; charset", "text/event-stream"},
		{"", ""},
		{"   ", "application/json"},
		{";;;", "text/"},
		{"TEXT/PLAIN", "text/plain"},
		{"应用/json", "application/json"},
		{"application/json", "application/xml"},
	}
	for _, s := range seeds {
		f.Add(s.a, s.b)
	}

	f.Fuzz(func(t *testing.T, a, b string) {
		got := httpheader.MediaTypeEqual(a, b)
		if rev := httpheader.MediaTypeEqual(b, a); got != rev {
			t.Fatalf("MediaTypeEqual not symmetric: (%q, %q)=%v but (%q, %q)=%v", a, b, got, b, a, rev)
		}
	})
}
