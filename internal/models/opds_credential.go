package models

// OPDSCredential is a library-scoped reader credential's public metadata.
type OPDSCredential struct {
	ID           string   `json:"id"`
	LibraryID    int64    `json:"libraryId"`
	Label        string   `json:"label"`
	CreatedAt    UnixTime `json:"createdAt"`
	ProgressSync bool     `json:"progressSync"`
}

// HashOPDSCredential hashes the password for lookup without storing the secret.
func HashOPDSCredential(password string) (string, error) {
	return hashIdentityToken(password, "OPDS credential")
}
