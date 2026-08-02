package main

import (
	"bytes"
	"testing"

	"github.com/wallstop/lit-ledger/internal/supervisor"
)

func TestGeneratedRewritesEveryDependencyImageReference(t *testing.T) {
	input := []byte("calibre=linuxserver/calibre:old ollama=ollama/ollama:old")

	calibre := imagePatterns["calibre"].ReplaceAll(input, []byte(supervisor.DefaultCalibreImage))
	output := imagePatterns["ollama"].ReplaceAll(calibre, []byte(supervisor.DefaultOllamaImage))

	want := []byte("calibre=" + supervisor.DefaultCalibreImage + " ollama=" + supervisor.DefaultOllamaImage)
	if !bytes.Equal(output, want) {
		t.Fatalf("generated output = %q, want %q", output, want)
	}
}

func TestNormalizeLineEndings(t *testing.T) {
	got := normalizeLineEndings([]byte("a\r\nb\rc\n"))
	if string(got) != "a\nb\nc\n" {
		t.Fatalf("normalized line endings = %q", got)
	}
}
