package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
)

func calibreTag(t *testing.T) string {
	t.Helper()
	tag, ok := strings.CutPrefix(supervisor.DefaultCalibreImage, "linuxserver/calibre:")
	if !ok {
		t.Fatalf("DefaultCalibreImage = %q, want a linuxserver/calibre reference", supervisor.DefaultCalibreImage)
	}
	return tag
}

func ollamaTag(t *testing.T) string {
	t.Helper()
	tag, ok := strings.CutPrefix(supervisor.DefaultOllamaImage, "ollama/ollama:")
	if !ok {
		t.Fatalf("DefaultOllamaImage = %q, want an ollama/ollama reference", supervisor.DefaultOllamaImage)
	}
	return tag
}

func TestGenerated(t *testing.T) {
	calibre := supervisor.DefaultCalibreImage
	ollama := supervisor.DefaultOllamaImage

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr string
	}{
		{
			name:  "deployable repo:tag references",
			input: "image: linuxserver/calibre:0.0.1\nimage: ollama/ollama:0.0.1\n",
			want:  "image: " + calibre + "\nimage: " + ollama + "\n",
		},
		{
			name:  "operator-facing prose references",
			input: "# linuxserver/calibre 0.0.1 — keep in lockstep\n# ollama/ollama 0.0.1 — keep in lockstep\n",
			want:  "# linuxserver/calibre " + calibreTag(t) + " — keep in lockstep\n# ollama/ollama " + ollamaTag(t) + " — keep in lockstep\n",
		},
		{
			name:  "both spellings in one file",
			input: "# linuxserver/calibre 0.0.1\nimage: linuxserver/calibre:0.0.1\n# ollama/ollama 0.0.1\nimage: ollama/ollama:0.0.1\n",
			want:  "# linuxserver/calibre " + calibreTag(t) + "\nimage: " + calibre + "\n# ollama/ollama " + ollamaTag(t) + "\nimage: " + ollama + "\n",
		},
		{
			name:  "CRLF input is normalized",
			input: "image: linuxserver/calibre:0.0.1\r\nimage: ollama/ollama:0.0.1\r\n",
			want:  "image: " + calibre + "\nimage: " + ollama + "\n",
		},
		{
			name:  "prose mentions that are not versions are left alone",
			input: "the linuxserver/calibre image and the ollama/ollama image\nimage: linuxserver/calibre:0.0.1\nimage: ollama/ollama:0.0.1\n",
			want:  "the linuxserver/calibre image and the ollama/ollama image\nimage: " + calibre + "\nimage: " + ollama + "\n",
		},
		{
			name:    "missing calibre reference fails closed",
			input:   "image: ollama/ollama:0.0.1\n",
			wantErr: "missing calibre image reference",
		},
		{
			name:    "missing ollama reference fails closed",
			input:   "image: linuxserver/calibre:0.0.1\n",
			wantErr: "missing ollama image reference",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "artifact.yml")
			if err := os.WriteFile(path, []byte(tc.input), 0o600); err != nil {
				t.Fatalf("writing fixture: %v", err)
			}

			got, err := generated(path)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("generated() = %q, want error %q", got, tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("generated() error = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("generated() error = %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("generated() = %q, want %q", got, tc.want)
			}
		})
	}
}

// The generator is only correct if every file it governs actually contains the
// references it claims to own; a governed file that silently stopped matching
// would make `-check` pass while the anchor drifts.
func TestGeneratedIsIdempotentAcrossGovernedFiles(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("resolving repo root: %v", err)
	}

	for _, rel := range governedFiles {
		t.Run(rel, func(t *testing.T) {
			path := filepath.Join(repoRoot, rel)
			first, err := generated(path)
			if err != nil {
				t.Fatalf("generated(%s) error = %v", rel, err)
			}

			roundTrip := filepath.Join(t.TempDir(), filepath.Base(rel))
			if err := os.WriteFile(roundTrip, first, 0o600); err != nil {
				t.Fatalf("writing round-trip fixture: %v", err)
			}
			second, err := generated(roundTrip)
			if err != nil {
				t.Fatalf("generated(round-trip of %s) error = %v", rel, err)
			}
			if string(second) != string(first) {
				t.Fatalf("generated(%s) is not idempotent", rel)
			}
		})
	}
}

func TestNormalizeLineEndings(t *testing.T) {
	got := normalizeLineEndings([]byte("a\r\nb\rc\n"))
	if string(got) != "a\nb\nc\n" {
		t.Fatalf("normalized line endings = %q", got)
	}
}
