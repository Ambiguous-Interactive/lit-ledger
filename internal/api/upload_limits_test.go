package api

import "testing"

func TestImportUploadBodyLimitProvidesHeadroomOverFileLimit(t *testing.T) {
	t.Parallel()

	if MaxImportFileSizeBytes <= 0 {
		t.Fatalf("MaxImportFileSizeBytes must be positive, got %d", MaxImportFileSizeBytes)
	}
	if ImportUploadBodyLimitBytes <= MaxImportFileSizeBytes {
		t.Fatalf(
			"ImportUploadBodyLimitBytes must exceed MaxImportFileSizeBytes: got %d <= %d",
			ImportUploadBodyLimitBytes,
			MaxImportFileSizeBytes,
		)
	}

	const expectedHeadroom = importUploadBodyLimitHeadroomBytes
	if got := ImportUploadBodyLimitBytes - MaxImportFileSizeBytes; got != expectedHeadroom {
		t.Fatalf("import body-limit headroom = %d, want %d", got, expectedHeadroom)
	}
}
