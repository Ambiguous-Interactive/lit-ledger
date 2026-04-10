package api

const (
	MaxImportFileSizeMiB = 100

	// MaxImportFileSizeBytes is the largest accepted import file payload.
	MaxImportFileSizeBytes = MaxImportFileSizeMiB * 1024 * 1024

	// Keep multipart overhead headroom above the raw file-size limit so imports
	// fail on explicit file validation instead of generic middleware limits.
	importUploadBodyLimitHeadroomBytes = 10 * 1024 * 1024
	ImportUploadBodyLimitBytes         = MaxImportFileSizeBytes + importUploadBodyLimitHeadroomBytes
)
