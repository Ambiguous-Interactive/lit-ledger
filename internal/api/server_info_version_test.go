package api

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersionReportsStampedVersionOrDev(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		{name: "release tag", info: &debug.BuildInfo{Main: debug.Module{Version: "v1.4.0"}}, ok: true, want: "v1.4.0"},
		{name: "pseudo-version", info: &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20261205035634-a78c02a259ed+dirty"}}, ok: true, want: "v0.0.0-20261205035634-a78c02a259ed+dirty"},
		{name: "build without version control", info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, ok: true, want: develBuildVersion},
		{name: "empty main version", info: &debug.BuildInfo{}, ok: true, want: develBuildVersion},
		{name: "no build info", ok: false, want: develBuildVersion},
		{name: "nil build info", ok: true, want: develBuildVersion},
		{name: "stamped version wins over module version", stamped: "v2.0.0", info: &debug.BuildInfo{Main: debug.Module{Version: "v1.4.0"}}, ok: true, want: "v2.0.0"},
		{name: "stamped version wins over missing build info", stamped: "v2.0.0", ok: false, want: "v2.0.0"},
		{name: "empty stamp falls back to module version", stamped: "", info: &debug.BuildInfo{Main: debug.Module{Version: "v1.4.0"}}, ok: true, want: "v1.4.0"},
		{name: "empty stamp with devel build falls back to dev", stamped: "", info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, ok: true, want: develBuildVersion},
		{name: "empty stamp with no build info falls back to dev", stamped: "", ok: false, want: develBuildVersion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := buildVersion(tc.stamped, func() (*debug.BuildInfo, bool) { return tc.info, tc.ok })
			if got != tc.want {
				t.Fatalf("buildVersion(%q) = %q, want %q", tc.stamped, got, tc.want)
			}
		})
	}
}
