package services

import (
	"bytes"
	"image/jpeg"
	"strings"
	"testing"
)

func TestGeneratedEPUBCoverTitleFallback(t *testing.T) {
	t.Parallel()
	const digest = "fixture-digest"
	var neutral bytes.Buffer
	if err := renderGeneratedEPUBCover(&neutral, "", digest); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, title string
		neutral     bool
	}{
		{name: "displayable", title: "The Paper Observatory"},
		{name: "unsupported script", title: "図書館", neutral: true},
		{name: "long title", title: strings.Repeat("observatory", 5000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			if err := renderGeneratedEPUBCover(&output, tc.title, digest); err != nil {
				t.Fatal(err)
			}
			if match := bytes.Equal(output.Bytes(), neutral.Bytes()); match != tc.neutral {
				t.Errorf("generated cover equals the titleless image = %t, want %t", match, tc.neutral)
			}
			img, err := jpeg.Decode(&output)
			if err != nil || img.Bounds().Dx() != generatedCoverWidth || img.Bounds().Dy() != generatedCoverHeight {
				t.Fatalf("generated cover failed JPEG or dimension validation: %v", err)
			}
		})
	}
}
