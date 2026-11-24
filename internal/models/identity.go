package models

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

const (
	// IdentityTokenHashPrefix prefixes canonical identity verifier hashes.
	IdentityTokenHashPrefix = "sha256:"
	// IdentityTokenHashHexLength is the lowercase hex SHA-256 digest length.
	IdentityTokenHashHexLength = 64
	// IdentityTokenHashLength is the complete canonical identity verifier hash length.
	IdentityTokenHashLength = len(IdentityTokenHashPrefix) + IdentityTokenHashHexLength
	// SessionTokenHashPrefix prefixes canonical bearer-session token hashes.
	SessionTokenHashPrefix = IdentityTokenHashPrefix
	// SessionTokenHashHexLength is the lowercase hex SHA-256 digest length for sessions.
	SessionTokenHashHexLength = IdentityTokenHashHexLength
	// SessionTokenHashLength is the complete canonical session token hash length.
	SessionTokenHashLength = IdentityTokenHashLength
	// InvitationTokenHashPrefix prefixes canonical invitation token hashes.
	InvitationTokenHashPrefix = IdentityTokenHashPrefix
	// InvitationTokenHashHexLength is the lowercase hex SHA-256 digest length for invitations.
	InvitationTokenHashHexLength = IdentityTokenHashHexLength
	// InvitationTokenHashLength is the complete canonical invitation token hash length.
	InvitationTokenHashLength = IdentityTokenHashLength
	// DefaultLibraryID is the migration-created shared library that owns
	// legacy single-library data and old-binary writes during rollout.
	DefaultLibraryID int64 = 1
)

// NormalizeLibraryIDForRead maps legacy zero-valued library ids to the shared
// default library. Repository writes should validate/default ownership before
// persistence; this helper is for read-side authorization boundaries that may
// still observe old rows or test doubles.
func NormalizeLibraryIDForRead(libraryID int64) int64 {
	if libraryID == 0 {
		return DefaultLibraryID
	}
	return libraryID
}

// UserStatusActive is the normal account state.
const UserStatusActive = "active"

// UserStatusDisabled prevents new authentication while preserving account data.
const UserStatusDisabled = "disabled"

// UserStatusDeleted marks an account as deleted without reusing its identity.
const UserStatusDeleted = "deleted"

// InvitationRoleInstanceAdmin grants service-wide administrative access.
const InvitationRoleInstanceAdmin = "instance_admin"

// InvitationRoleLibraryAdmin grants administrative access within one library.
const InvitationRoleLibraryAdmin = "library_admin"

// InvitationRoleContributor grants write access to shared library content.
const InvitationRoleContributor = "contributor"

// InvitationRoleReader grants read-only access to shared library content.
const InvitationRoleReader = "reader"

// InvitationRoleRevoked marks a revoked membership or invitation role.
const InvitationRoleRevoked = "revoked"

// LibraryScopePrefix prefixes canonical library invitation scopes.
const LibraryScopePrefix = "library:"

// FormatLibraryScope formats a canonical library invitation scope.
func FormatLibraryScope(libraryID int64) string {
	return LibraryScopePrefix + strconv.FormatInt(libraryID, 10)
}

// ParseLibraryScopeID parses a canonical library invitation scope.
func ParseLibraryScopeID(scope string) (int64, error) {
	if scope != strings.TrimSpace(scope) || !strings.HasPrefix(scope, LibraryScopePrefix) {
		return 0, fmt.Errorf("library scope must use %s<id>", LibraryScopePrefix)
	}
	rawID := strings.TrimPrefix(scope, LibraryScopePrefix)
	if rawID == "" {
		return 0, fmt.Errorf("library scope missing id")
	}
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != rawID {
		return 0, fmt.Errorf("library scope id must be a positive decimal integer")
	}
	return id, nil
}

// IsLibraryMembershipRole reports whether role can be stored on a
// library_memberships row.
func IsLibraryMembershipRole(role string) bool {
	switch role {
	case InvitationRoleLibraryAdmin,
		InvitationRoleContributor,
		InvitationRoleReader,
		InvitationRoleRevoked:
		return true
	default:
		return false
	}
}

// IsRedeemableLibraryRole reports whether an invitation role grants active
// library membership at redemption time.
func IsRedeemableLibraryRole(role string) bool {
	switch role {
	case InvitationRoleLibraryAdmin,
		InvitationRoleContributor,
		InvitationRoleReader:
		return true
	default:
		return false
	}
}

// HashOIDCState hashes a raw OIDC state value into the canonical persisted
// format.
func HashOIDCState(rawState string) (string, error) {
	return hashIdentityToken(rawState, "oidc state")
}

// HashOIDCNativeHandoffVerifier hashes a raw native-app OIDC handoff verifier
// into the canonical persisted format.
func HashOIDCNativeHandoffVerifier(rawVerifier string) (string, error) {
	return hashIdentityToken(rawVerifier, "oidc native handoff verifier")
}

// HashSessionToken hashes a raw bearer session token into the canonical
// persisted format.
func HashSessionToken(rawToken string) (string, error) {
	return hashIdentityToken(rawToken, "session")
}

// HashInvitationToken hashes a raw invitation token into the canonical
// persisted format.
func HashInvitationToken(rawToken string) (string, error) {
	return hashIdentityToken(rawToken, "invitation")
}

func hashIdentityToken(rawToken, label string) (string, error) {
	if rawToken == "" {
		return "", fmt.Errorf("%s token is empty", label)
	}
	sum := sha256.Sum256([]byte(rawToken))
	return IdentityTokenHashPrefix + hex.EncodeToString(sum[:]), nil
}

// IsCanonicalSessionTokenHash reports whether tokenHash is the canonical
// session-token storage format.
func IsCanonicalSessionTokenHash(tokenHash string) bool {
	return isCanonicalIdentityTokenHash(tokenHash, SessionTokenHashPrefix, SessionTokenHashHexLength)
}

// IsCanonicalInvitationTokenHash reports whether tokenHash is the canonical
// invitation-token storage format.
func IsCanonicalInvitationTokenHash(tokenHash string) bool {
	return isCanonicalIdentityTokenHash(tokenHash, InvitationTokenHashPrefix, InvitationTokenHashHexLength)
}

// IsCanonicalOIDCStateHash reports whether tokenHash is the canonical OIDC
// state storage format.
func IsCanonicalOIDCStateHash(tokenHash string) bool {
	return isCanonicalIdentityTokenHash(tokenHash, IdentityTokenHashPrefix, IdentityTokenHashHexLength)
}

func isCanonicalIdentityTokenHash(tokenHash, prefix string, hexLength int) bool {
	if len(tokenHash) != len(prefix)+hexLength {
		return false
	}
	if tokenHash[:len(prefix)] != prefix {
		return false
	}
	for _, c := range tokenHash[len(prefix):] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// User represents an authenticated account profile.
type User struct {
	ID             int64    `json:"id"`
	DisplayName    string   `json:"displayName"`
	Email          string   `json:"email,omitempty"`
	AvatarURL      string   `json:"avatarUrl,omitempty"`
	AvatarAssetRef string   `json:"avatarAssetRef,omitempty"`
	Status         string   `json:"status"`
	CreatedAt      UnixTime `json:"createdAt"`
	UpdatedAt      UnixTime `json:"updatedAt"`
}

// ExternalIdentity binds a user to a stable provider issuer and subject.
type ExternalIdentity struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"userId"`
	Provider      string    `json:"provider"`
	Issuer        string    `json:"issuer"`
	Subject       string    `json:"subject"`
	EmailSnapshot string    `json:"emailSnapshot,omitempty"`
	LastLoginAt   *UnixTime `json:"lastLoginAt,omitempty"`
	CreatedAt     UnixTime  `json:"createdAt"`
	UpdatedAt     UnixTime  `json:"updatedAt"`
}

// Session represents a revocable authenticated client session.
type Session struct {
	ID                int64     `json:"id"`
	TokenHash         string    `json:"-"`
	UserID            int64     `json:"userId"`
	ExpiresAt         UnixTime  `json:"expiresAt"`
	RevokedAt         *UnixTime `json:"revokedAt,omitempty"`
	UserAgent         string    `json:"userAgent,omitempty"`
	IPAddress         string    `json:"ipAddress,omitempty"`
	LineageID         *int64    `json:"-"`
	AbsoluteExpiresAt *UnixTime `json:"absoluteExpiresAt,omitempty"`
	CreatedAt         UnixTime  `json:"createdAt"`
	UpdatedAt         UnixTime  `json:"updatedAt"`
}

// OIDCAuthState stores one short-lived authorization-code flow state.
type OIDCAuthState struct {
	ID                        int64    `json:"id"`
	StateHash                 string   `json:"-"`
	NonceHash                 string   `json:"-"`
	CodeVerifier              string   `json:"-"`
	RedirectURI               string   `json:"redirectUri"`
	NativeHandoffVerifierHash string   `json:"-"`
	InvitationTokenHash       string   `json:"-"`
	ExpiresAt                 UnixTime `json:"expiresAt"`
	UserAgent                 string   `json:"userAgent,omitempty"`
	IPAddress                 string   `json:"ipAddress,omitempty"`
	CreatedAt                 UnixTime `json:"createdAt"`
	UpdatedAt                 UnixTime `json:"updatedAt"`
}

// Invitation represents an invite that can later be redeemed into membership.
type Invitation struct {
	ID               int64     `json:"id"`
	TargetEmail      string    `json:"targetEmail,omitempty"`
	Label            string    `json:"label,omitempty"`
	LibraryScope     string    `json:"libraryScope,omitempty"`
	Role             string    `json:"role"`
	RequireOIDC      bool      `json:"requireOidc,omitempty"`
	TokenHash        string    `json:"-"`
	ExpiresAt        UnixTime  `json:"expiresAt"`
	RedeemedAt       *UnixTime `json:"redeemedAt,omitempty"`
	RedeemedByUserID *int64    `json:"redeemedByUserId,omitempty"`
	RevokedAt        *UnixTime `json:"revokedAt,omitempty"`
	CreatedByUserID  *int64    `json:"createdByUserId,omitempty"`
	CreatedAt        UnixTime  `json:"createdAt"`
	UpdatedAt        UnixTime  `json:"updatedAt"`
}

// Library represents a shared collection boundary for role memberships.
type Library struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description,omitempty"`
	CreatedByUserID *int64   `json:"createdByUserId,omitempty"`
	CreatedAt       UnixTime `json:"createdAt"`
	UpdatedAt       UnixTime `json:"updatedAt"`
}

// Collection represents a curated subset of books inside one shared library.
type Collection struct {
	ID              int64    `json:"id"`
	LibraryID       int64    `json:"libraryId"`
	Name            string   `json:"name"`
	Description     string   `json:"description,omitempty"`
	CreatedByUserID *int64   `json:"createdByUserId,omitempty"`
	CreatedAt       UnixTime `json:"createdAt"`
	UpdatedAt       UnixTime `json:"updatedAt"`
}

// CollectionBook records one book assignment inside a collection.
type CollectionBook struct {
	CollectionID  int64    `json:"collectionId"`
	BookID        int64    `json:"bookId"`
	AddedByUserID *int64   `json:"addedByUserId,omitempty"`
	CreatedAt     UnixTime `json:"createdAt"`
}

// LibraryMembership records a user's role within one shared library.
type LibraryMembership struct {
	LibraryID       int64     `json:"libraryId"`
	UserID          int64     `json:"userId"`
	Role            string    `json:"role"`
	GrantedByUserID *int64    `json:"grantedByUserId,omitempty"`
	RevokedAt       *UnixTime `json:"revokedAt,omitempty"`
	CreatedAt       UnixTime  `json:"createdAt"`
	UpdatedAt       UnixTime  `json:"updatedAt"`
}

// LibraryMembershipWithUser includes user summary fields for membership
// management responses.
type LibraryMembershipWithUser struct {
	LibraryMembership
	UserDisplayName string `json:"userDisplayName"`
	UserEmail       string `json:"userEmail,omitempty"`
	UserStatus      string `json:"userStatus"`
}

// InstanceAdmin records service-wide administrative authority for a user.
type InstanceAdmin struct {
	UserID          int64    `json:"userId"`
	GrantedByUserID *int64   `json:"grantedByUserId,omitempty"`
	Bootstrap       bool     `json:"bootstrap"`
	GrantedAt       UnixTime `json:"grantedAt"`
}
