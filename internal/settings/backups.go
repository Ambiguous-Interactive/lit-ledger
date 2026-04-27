package settings

// Mega library backup configuration. The serialized JSON value is owned
// by internal/services/mega_backup_service.go; "reset" semantics is
// "clear the configured policy," which a generic overwrite-to-default
// cannot express. Resetable=false; the dedicated Mega-backup API
// performs targeted edits.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "mega_library_backup",
			Kind:        KindJSON,
			Group:       "Backups",
			Label:       "Mega library backup configuration",
			Description: "Configured source/destination paths, retention policy, and verification settings for the mega library backup workflow.",
			Default:     nil,
			Surfaced:    true,
			Resetable:   false,
			Sensitivity: SensPublic,
		},
	)
}
