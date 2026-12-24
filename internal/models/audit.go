package models

import (
	"strings"
	"unicode/utf8"
)

const MaxAuditUserAgentBytes = 512

const (
	// AuditOutcomeSuccess marks an action that completed successfully.
	AuditOutcomeSuccess = "success"
	// AuditOutcomeFailure marks an attempted action that failed.
	AuditOutcomeFailure = "failure"
)

const (
	// AuditEventFirstAdminBootstrapped records first-admin creation.
	AuditEventFirstAdminBootstrapped = "first_admin_bootstrapped"
	// AuditEventRecoverySessionCreated records emergency recovery session creation.
	AuditEventRecoverySessionCreated = "recovery_session_created"
	// AuditEventOIDCLoginCompleted records a completed OIDC login.
	AuditEventOIDCLoginCompleted = "oidc_login_completed"
	// AuditEventOIDCLoginStarted records an attempted OIDC login start.
	AuditEventOIDCLoginStarted = "oidc_login_started"
	// AuditEventSessionLoggedOut records a session logout/revocation.
	AuditEventSessionLoggedOut = "session_logged_out"
	// AuditEventSessionRefreshed records bearer-session rotation.
	AuditEventSessionRefreshed = "session_refreshed"
	// AuditEventInvitationCreated records invitation creation.
	AuditEventInvitationCreated = "invitation_created"
	// AuditEventInvitationRevoked records invitation revocation.
	AuditEventInvitationRevoked = "invitation_revoked"
	// AuditEventInvitationRedeemed records invitation redemption.
	AuditEventInvitationRedeemed = "invitation_redeemed"
	// AuditEventLibraryCreated records shared-library creation.
	AuditEventLibraryCreated = "library_created"
	// AuditEventLibraryUpdated records shared-library metadata updates.
	AuditEventLibraryUpdated = "library_updated"
	// AuditEventMembershipGranted records a library or instance role grant.
	AuditEventMembershipGranted = "membership_granted"
	// AuditEventMembershipRevoked records a library membership revocation.
	AuditEventMembershipRevoked = "membership_revoked"
	// AuditEventBookFormatDownloaded records an authorized book format download.
	AuditEventBookFormatDownloaded = "book_format_downloaded"
	// AuditEventEPUBAssetRemoved records removal of a library's EPUB copy.
	AuditEventEPUBAssetRemoved = "epub_asset_removed"
	// AuditEventOPDSCredentialIssued records creation of a scoped OPDS credential.
	AuditEventOPDSCredentialIssued = "opds_credential_issued"
	// AuditEventOPDSCredentialRevoked records removal of an OPDS credential.
	AuditEventOPDSCredentialRevoked = "opds_credential_revoked"
	// AuditEventContentReportCreated records a member filing a book or member report.
	AuditEventContentReportCreated = "content_report_created"
	// AuditEventContentReportDismissed records a library admin dismissing a report.
	AuditEventContentReportDismissed = "content_report_dismissed"
)

const (
	// AuditTargetUser identifies a user account target.
	AuditTargetUser = "user"
	// AuditTargetSession identifies a bearer session target.
	AuditTargetSession = "session"
	// AuditTargetInvitation identifies an invitation target.
	AuditTargetInvitation = "invitation"
	// AuditTargetLibrary identifies a shared library target.
	AuditTargetLibrary = "library"
	// AuditTargetLibraryMembership identifies a library membership target.
	AuditTargetLibraryMembership = "library_membership"
	// AuditTargetBookFormat identifies a downloadable book format target.
	AuditTargetBookFormat = "book_format"
	// AuditTargetEPUBAsset identifies a library-owned EPUB copy.
	AuditTargetEPUBAsset = "epub_asset"
	// AuditTargetOPDSCredential identifies an OPDS credential by its public ID.
	AuditTargetOPDSCredential = "opds_credential"
	// AuditTargetContentReport identifies a member-filed content report.
	AuditTargetContentReport = "content_report"
)

// AuditEvent is an append-only administrative/security event.
type AuditEvent struct {
	ID             int64             `json:"id"`
	OccurredAt     UnixTime          `json:"occurredAt"`
	EventType      string            `json:"eventType"`
	Outcome        string            `json:"outcome"`
	ActorUserID    *int64            `json:"actorUserId,omitempty"`
	ActorSessionID *int64            `json:"actorSessionId,omitempty"`
	TargetUserID   *int64            `json:"targetUserId,omitempty"`
	LibraryID      *int64            `json:"libraryId,omitempty"`
	TargetType     string            `json:"targetType"`
	TargetID       string            `json:"targetId"`
	IPAddress      string            `json:"ipAddress,omitempty"`
	UserAgent      string            `json:"userAgent,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

// IsAuditOutcome reports whether outcome is a supported audit result.
func IsAuditOutcome(outcome string) bool {
	switch outcome {
	case AuditOutcomeSuccess, AuditOutcomeFailure:
		return true
	default:
		return false
	}
}

// NormalizeAuditUserAgent trims invalid data and caps storage/exposure size.
func NormalizeAuditUserAgent(userAgent string) string {
	userAgent = strings.ToValidUTF8(strings.TrimSpace(userAgent), "")
	if len(userAgent) <= MaxAuditUserAgentBytes {
		return userAgent
	}
	truncated := userAgent[:MaxAuditUserAgentBytes]
	for !utf8.ValidString(truncated) && len(truncated) > 0 {
		truncated = truncated[:len(truncated)-1]
	}
	return truncated
}
