package models

// MegaBackupRecord represents a Mega Library backup run.
type MegaBackupRecord struct {
	ID                  int64     `json:"id"`
	SourcePath          string    `json:"sourcePath"`
	DestinationPath     string    `json:"destinationPath"`
	BackupType          string    `json:"backupType"`
	Status              string    `json:"status"`
	TotalFiles          int64     `json:"totalFiles"`
	TotalSize           int64     `json:"totalSize"`
	FilesCopied         int64     `json:"filesCopied"`
	BytesCopied         int64     `json:"bytesCopied"`
	FilesSkipped        int64     `json:"filesSkipped"`
	MetadataDBBackedUp  bool      `json:"metadataDbBackedUp"`
	VerificationStatus  string    `json:"verificationStatus,omitempty"`
	VerificationDetails string    `json:"verificationDetails,omitempty"`
	ErrorMessage        string    `json:"errorMessage,omitempty"`
	StartedAt           UnixTime  `json:"startedAt"`
	CompletedAt         *UnixTime `json:"completedAt,omitempty"`
	DurationMs          int64     `json:"durationMs"`
}

// MegaBackupManifestEntry represents a single file in a mega backup manifest.
type MegaBackupManifestEntry struct {
	ID           int64    `json:"id"`
	BackupID     int64    `json:"backupId"`
	FilePath     string   `json:"filePath"`
	RelativePath string   `json:"relativePath"`
	FileSize     int64    `json:"fileSize"`
	ModTime      UnixTime `json:"modTime"`
	SHA256Hash   string   `json:"sha256Hash,omitempty"`
	CreatedAt    UnixTime `json:"createdAt"`
}

// MegaBackupConfig holds configuration for the Mega Library backup feature.
type MegaBackupConfig struct {
	Enabled              bool   `json:"enabled"`
	SourcePath           string `json:"sourcePath"`
	DestinationPath      string `json:"destinationPath"`
	Frequency            string `json:"frequency"`
	Time                 string `json:"time"`
	DayOfWeek            string `json:"dayOfWeek"`
	VerifyAfterBackup    bool   `json:"verifyAfterBackup"`
	VerifyFileHashes     bool   `json:"verifyFileHashes"`
	HashSamplePercentage int    `json:"hashSamplePercentage"`
	RetentionCount       int    `json:"retentionCount"`
	RetentionDays        int    `json:"retentionDays"`
	Compression          bool   `json:"compression"`
	NotifyOnSuccess      bool   `json:"notifyOnSuccess"`
	NotifyOnFailure      bool   `json:"notifyOnFailure"`
	MaxBandwidthMbps     int    `json:"maxBandwidthMbps"`
}

// MegaBackupVerifyResult holds the results of a backup verification.
type MegaBackupVerifyResult struct {
	Status           string `json:"status"`
	MetadataDBOK     bool   `json:"metadataDbOk"`
	FileCountMatch   bool   `json:"fileCountMatch"`
	FileSizeMatch    bool   `json:"fileSizeMatch"`
	HashChecksRun    int    `json:"hashChecksRun"`
	HashChecksPassed int    `json:"hashChecksPassed"`
	Details          string `json:"details"`
}

// MegaBackupRestoreRequest holds parameters for a restore operation.
type MegaBackupRestoreRequest struct {
	BackupID    int64  `json:"backupId"`
	TargetPath  string `json:"targetPath"`
	DryRun      bool   `json:"dryRun"`
	RestoreDB   bool   `json:"restoreDb"`
	PathPattern string `json:"pathPattern,omitempty"`
}

// MegaBackupRestoreResult holds the results of a restore operation.
type MegaBackupRestoreResult struct {
	DryRun        bool     `json:"dryRun"`
	FilesRestored int64    `json:"filesRestored"`
	BytesRestored int64    `json:"bytesRestored"`
	DBRestored    bool     `json:"dbRestored"`
	Errors        []string `json:"errors,omitempty"`
}
