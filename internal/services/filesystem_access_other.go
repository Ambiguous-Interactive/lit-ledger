//go:build !unix && !windows

package services

// isReadable and isWritable stubs for exotic targets (plan9, js/wasm,
// etc.) where neither unix.Access nor the Windows mode-bit check
// applies. Returning false is the safest default: callers must treat
// the result as a UI hint, and a conservative "not writable" falls
// through to the backend's authoritative write-time check.
//
// In practice internal/services is currently unbuildable on these
// targets because modernc.org/libc lacks a port, so these stubs are
// defense-in-depth against a future where libc grows support.

func isReadable(path string) bool { return false }

func isWritable(path string) bool { return false }
