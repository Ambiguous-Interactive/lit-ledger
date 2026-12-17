package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
)

func TestParseSocketDirChmodPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    supervisor.SocketDirChmodPolicy
		wantErr bool
	}{
		{
			name: "empty defaults to strict",
			raw:  "",
			want: supervisor.SocketDirChmodPolicyStrict,
		},
		{
			name: "whitespace defaults to strict",
			raw:  "   \t\n",
			want: supervisor.SocketDirChmodPolicyStrict,
		},
		{
			name: "strict explicit",
			raw:  "strict",
			want: supervisor.SocketDirChmodPolicyStrict,
		},
		{
			name: "strict case insensitive and trimmed",
			raw:  "  StRiCt  ",
			want: supervisor.SocketDirChmodPolicyStrict,
		},
		{
			name: "relaxed case insensitive and trimmed",
			raw:  "  ReLaXeD  ",
			want: supervisor.SocketDirChmodPolicyRelaxed,
		},
		{
			name:    "invalid",
			raw:     "permissive",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseSocketDirChmodPolicy(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseSocketDirChmodPolicy(%q) unexpectedly succeeded", tt.raw)
				}
				if got != supervisor.SocketDirChmodPolicyStrict {
					t.Fatalf("parseSocketDirChmodPolicy(%q) policy=%v, want strict on error", tt.raw, got)
				}
				if want := "SUPERVISOR_SOCKET_DIR_CHMOD_POLICY"; !strings.Contains(err.Error(), want) {
					t.Fatalf("parse error %q does not reference %q", err.Error(), want)
				}
				if !strings.Contains(err.Error(), "strict or relaxed") {
					t.Fatalf("parse error %q does not describe allowed values", err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("parseSocketDirChmodPolicy(%q): %v", tt.raw, err)
			}
			if got != tt.want {
				t.Fatalf("parseSocketDirChmodPolicy(%q)=%v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

// TestLogSupervisorEnv_LogsAllKeys captures the slog output of
// logSupervisorEnv and asserts that EVERY key in supervisorEnvKeys
// produces exactly one record with the resolved value (or the literal
// "<unset>" sentinel when the env var is empty). Operators rely on the
// presence/absence of these lines to diagnose misconfiguration before
// the supervisor even tries to talk to docker, so a regression that
// drops a key (or rewrites the sentinel) silently breaks debugging.
//
// The test cannot run in parallel because it uses t.Setenv. The mix of
// "set" and "unset" cases below exercises both code paths in the loop.
func TestLogSupervisorEnv_LogsAllKeys(t *testing.T) {
	// Mark every supervisorEnvKey as either "set" or "unset". We
	// alternate so the assertion below sees both branches of the
	// `val == ""` ternary.
	wantValues := make(map[string]string, len(supervisorEnvKeys))
	for i, key := range supervisorEnvKeys {
		if i%2 == 0 {
			value := "/tmp/test-" + key
			t.Setenv(key, value)
			wantValues[key] = value
		} else {
			t.Setenv(key, "")
			wantValues[key] = "<unset>"
		}
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{}))
	logSupervisorEnv(logger)

	out := buf.String()
	// One record per key — we count occurrences of the message prefix
	// to catch a regression that emits zero or duplicate lines.
	msgCount := strings.Count(out, "msg=supervisor.env")
	if msgCount != len(supervisorEnvKeys) {
		t.Fatalf("expected %d supervisor.env records, got %d.\noutput:\n%s",
			len(supervisorEnvKeys), msgCount, out)
	}
	for key, want := range wantValues {
		if !strings.Contains(out, "key="+key) {
			t.Errorf("output missing key=%q line.\noutput:\n%s", key, out)
		}
		// The text handler quotes string values that contain special
		// characters; our wantValues are simple paths or the bare
		// "<unset>" sentinel, so a contains-check is sufficient.
		if !strings.Contains(out, want) {
			t.Errorf("output missing resolved value %q for key %q.\noutput:\n%s",
				want, key, out)
		}
	}
}

// TestSupervisorEnvKeys_IncludesHostPathEnvs is a regression guard
// against a future drop of the post-cutover host-path env reads from
// the diagnostic log slice. defaultServiceSpecs refuses to start when
// SUPERVISOR_CALIBRE_CONFIG_HOST_PATH is unset or bind-mode Ollama lacks
// SUPERVISOR_OLLAMA_DATA_HOST_PATH; if those keys silently disappear from
// supervisorEnvKeys, the operator-facing log loses the very lines that
// name the failure mode at startup. Ollama's storage-mode and volume-name
// envs are also load-bearing operator diagnostics post-cutover.
func TestSupervisorEnvKeys_IncludesHostPathEnvs(t *testing.T) {
	t.Parallel()
	required := []string{
		"SUPERVISOR_CALIBRE_CONFIG_HOST_PATH",
		"SUPERVISOR_OLLAMA_STORAGE_MODE",
		"SUPERVISOR_OLLAMA_DATA_HOST_PATH",
		"SUPERVISOR_OLLAMA_DATA_VOLUME_NAME",
	}
	have := make(map[string]bool, len(supervisorEnvKeys))
	for _, k := range supervisorEnvKeys {
		have[k] = true
	}
	for _, key := range required {
		if !have[key] {
			t.Errorf("supervisorEnvKeys missing %q; the supervisor.env log loop "+
				"would no longer surface this var at startup", key)
		}
	}
}
