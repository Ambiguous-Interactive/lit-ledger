package db

import (
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func notificationDeliveryAudiencePredicate(userAlias string, libraryID *int64) (string, []any, error) {
	if userAlias == "" {
		return "", nil, fmt.Errorf("notification delivery audience: user alias is required")
	}
	instanceAdminPredicate := `EXISTS (
			SELECT 1 FROM instance_admins ia
			WHERE ia.user_id = ` + userAlias + `.id
		)`
	if libraryID == nil {
		return instanceAdminPredicate, nil, nil
	}
	normalized := models.NormalizeLibraryIDForRead(*libraryID)
	if err := requirePositiveLibraryID("notification delivery audience", normalized); err != nil {
		return "", nil, err
	}
	return `(` + instanceAdminPredicate + ` OR EXISTS (
			SELECT 1 FROM library_memberships lm
			WHERE lm.library_id = ?
				AND lm.user_id = ` + userAlias + `.id
				AND lm.role IN (?, ?, ?)
				AND lm.revoked_at IS NULL
		))`, []any{
		normalized,
		models.InvitationRoleLibraryAdmin,
		models.InvitationRoleContributor,
		models.InvitationRoleReader,
	}, nil
}
