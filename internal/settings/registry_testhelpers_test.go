package settings

// swapForTest atomically replaces the registry with snapshot and
// returns the previous contents. Callers that want a clean slate pass
// a fresh empty map; callers that want to inject a known fixture pass
// it directly. Restoring is `swapForTest(saved)`. The atomic
// snapshot+install eliminates the small window in which a parallel
// goroutine running a t.Parallel-marked test could observe an empty
// registry between resetForTest and the first Register call from a
// fixture.
//
// This helper is callable only from _test.go files; exporting it
// would let production callers wipe registrations between init() and
// serve start.
func swapForTest(snapshot map[string]Setting) map[string]Setting {
	registryMu.Lock()
	defer registryMu.Unlock()
	prev := registry
	if snapshot == nil {
		registry = map[string]Setting{}
	} else {
		registry = make(map[string]Setting, len(snapshot))
		for k, v := range snapshot {
			registry[k] = v
		}
	}
	return prev
}
