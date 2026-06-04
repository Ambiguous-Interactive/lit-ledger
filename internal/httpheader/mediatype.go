// Package httpheader holds tiny, dependency-free helpers for comparing
// HTTP header values. It exists so media-type/Content-Type comparisons
// have a single source of truth: callers that hand-roll string equality
// against a literal like "application/json" silently reject valid values
// carrying parameters ("; charset=utf-8"), differing ASCII case, or
// surrounding whitespace. MediaTypeEqual centralizes the tolerant
// comparison so those footguns cannot recur across the codebase.
package httpheader

import (
	"mime"
	"strings"
)

// MediaTypeEqual reports whether headerValue and want share the same base
// media type, ignoring parameters (charset, boundary, …), surrounding
// whitespace, and ASCII case. Both inputs are reduced to their base media
// type before comparison, so either side may carry parameters
// (for example MediaTypeEqual("application/json", "application/json;
// charset=utf-8") is true). A value carrying a malformed parameter still
// compares on its base media type. An empty or typeless headerValue
// (one with no usable base media type) returns false.
func MediaTypeEqual(headerValue, want string) bool {
	got := baseMediaType(headerValue)
	return got != "" && got == baseMediaType(want)
}

// baseMediaType returns the lower-cased media type of an HTTP header value,
// dropping parameters and surrounding whitespace. It prefers mime.ParseMediaType
// (handles quoting/normalisation) but falls back to the substring before the
// first ';' so a valid media type carrying a malformed parameter
// (e.g. "text/event-stream; charset") still compares on its media type instead
// of failing closed.
func baseMediaType(v string) string {
	v = strings.TrimSpace(v)
	if mt, _, err := mime.ParseMediaType(v); err == nil {
		return mt
	}
	if i := strings.IndexByte(v, ';'); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return strings.ToLower(v)
}
