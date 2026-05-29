package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunRealRegistryPasses pins the contract that the live
// scripts/tools/registry.json passes every validator rule. A future
// edit that introduces a malformed entry (e.g. a checksum with the
// wrong length, a missing platform, an unpinned python package) trips
// this test before it ever reaches a deployed environment.
func TestRunRealRegistryPasses(t *testing.T) {
	// Resolve the repo-root registry by walking up from the test
	// binary's working directory. `go test` sets PWD to the package
	// dir (cmd/check-tool-registry), so two `..` hops land on the
	// repo root.
	registry := filepath.Join("..", "..", "scripts", "tools", "registry.json")
	if _, err := os.Stat(registry); err != nil {
		t.Fatalf("real registry not found at %s: %v", registry, err)
	}
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-registry", registry}, &stdout, &stderr); err != nil {
		t.Fatalf("run on real registry returned error: %v\nstderr:\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "OK") {
		t.Fatalf("expected OK in stdout, got: %q", stdout.String())
	}
}

// TestRunBadChecksumFails proves that a malformed actionlint checksum
// (wrong length) is detected and the program returns a non-nil error
// with a diagnostic that names the offending key.
func TestRunBadChecksumFails(t *testing.T) {
	registry := map[string]any{
		"tools": map[string]any{
			"actionlint": map[string]any{
				"kind":           "github-binary",
				"version":        "1.7.12",
				"repo":           "rhysd/actionlint",
				"asset_template": "actionlint_${version}_${os}_${arch}.${ext}",
				"archive_kind_per_os": map[string]any{
					"linux":   "tar.gz",
					"darwin":  "tar.gz",
					"windows": "zip",
				},
				"binary_name_per_os": map[string]any{
					"linux":   "actionlint",
					"darwin":  "actionlint",
					"windows": "actionlint.exe",
				},
				"checksums": map[string]any{
					// Too short to be SHA256.
					"linux_amd64":   "deadbeef",
					"darwin_amd64":  "5b44c3bc2255115c9b69e30efc0fecdf498fdb63c5d58e17084fd5f16324c644",
					"windows_amd64": "6e7241b51e6817ea6a047693d8e6fed13b31819c9a0dd6c5a726e1592d22f6e9",
				},
			},
		},
	}
	path := writeTempRegistry(t, registry)
	var stdout, stderr bytes.Buffer
	err := run([]string{"-registry", path}, &stdout, &stderr)
	if err == nil {
		t.Fatalf("expected non-nil error for bad checksum, got nil; stderr=%q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "linux_amd64") {
		t.Fatalf("expected violation to name linux_amd64 checksum, stderr=%q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "deadbeef") {
		t.Fatalf("expected violation to echo the bad value, stderr=%q", stderr.String())
	}
}

// TestRunMissingPlatformsFails proves that a github-binary entry that
// is missing a required-platform entry is detected. We omit darwin
// from archive_kind_per_os and assert the diagnostic.
func TestRunMissingPlatformsFails(t *testing.T) {
	registry := map[string]any{
		"tools": map[string]any{
			"actionlint": map[string]any{
				"kind":           "github-binary",
				"version":        "1.7.12",
				"repo":           "rhysd/actionlint",
				"asset_template": "actionlint_${version}_${os}_${arch}.${ext}",
				"archive_kind_per_os": map[string]any{
					"linux":   "tar.gz",
					"windows": "zip",
				},
				"binary_name_per_os": map[string]any{
					"linux":   "actionlint",
					"darwin":  "actionlint",
					"windows": "actionlint.exe",
				},
				"checksums": map[string]any{
					"linux_amd64": "8aca8db96f1b94770f1b0d72b6dddcb1ebb8123cb3712530b08cc387b349a3d8",
				},
			},
		},
	}
	path := writeTempRegistry(t, registry)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-registry", path}, &stdout, &stderr); err == nil {
		t.Fatalf("expected non-nil error for missing darwin entry; stderr=%q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "archive_kind_per_os.darwin") {
		t.Fatalf("expected diagnostic to name archive_kind_per_os.darwin; stderr=%q", stderr.String())
	}
}

// TestRunWindowsBinaryMustEndInExe proves the Windows-specific name
// rule for github-binary entries.
func TestRunWindowsBinaryMustEndInExe(t *testing.T) {
	registry := map[string]any{
		"tools": map[string]any{
			"actionlint": map[string]any{
				"kind":           "github-binary",
				"version":        "1.7.12",
				"repo":           "rhysd/actionlint",
				"asset_template": "actionlint_${version}_${os}_${arch}.${ext}",
				"archive_kind_per_os": map[string]any{
					"linux":   "tar.gz",
					"darwin":  "tar.gz",
					"windows": "zip",
				},
				"binary_name_per_os": map[string]any{
					"linux":   "actionlint",
					"darwin":  "actionlint",
					"windows": "actionlint", // missing .exe
				},
				"checksums": map[string]any{
					"linux_amd64": "8aca8db96f1b94770f1b0d72b6dddcb1ebb8123cb3712530b08cc387b349a3d8",
				},
			},
		},
	}
	path := writeTempRegistry(t, registry)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-registry", path}, &stdout, &stderr); err == nil {
		t.Fatalf("expected non-nil error for Windows binary missing .exe; stderr=%q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "must end in .exe") {
		t.Fatalf("expected diagnostic to mention .exe rule; stderr=%q", stderr.String())
	}
}

// TestRunPythonPackagePinned proves the python-module package field
// must be of the form <name>==<version> and that the name half must
// equal the tool key.
func TestRunPythonPackagePinned(t *testing.T) {
	cases := []struct {
		name        string
		pkg         string
		wantSubstr  string
		wantPresent bool
	}{
		// Unpinned package (no `==<version>`) — must fail.
		{
			name:        "unpinned",
			pkg:         "yamllint",
			wantSubstr:  "must match <name>==<version>",
			wantPresent: true,
		},
		// Pinned but wrong name — must fail with name-mismatch error.
		{
			name:        "wrong-name",
			pkg:         "ymllint==1.37.1",
			wantSubstr:  "must equal tool key",
			wantPresent: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry := map[string]any{
				"tools": map[string]any{
					"yamllint": map[string]any{
						"kind":    "python-module",
						"version": "1.37.1",
						"package": tc.pkg,
						"module":  "yamllint",
					},
				},
			}
			path := writeTempRegistry(t, registry)
			var stdout, stderr bytes.Buffer
			err := run([]string{"-registry", path}, &stdout, &stderr)
			if tc.wantPresent && err == nil {
				t.Fatalf("expected non-nil error; stderr=%q", stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantSubstr) {
				t.Fatalf("expected stderr to contain %q, got %q", tc.wantSubstr, stderr.String())
			}
		})
	}
}

// writeTempRegistry writes the supplied map as JSON to a temp file and
// returns its path. Test helper for the negative cases.
func writeTempRegistry(t *testing.T, registry map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	data, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		t.Fatalf("marshalling temp registry: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("writing temp registry: %v", err)
	}
	return path
}
