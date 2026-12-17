package db

import (
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

func pushEnabledPreferencePredicate(d dialect.Dialect, preferenceAlias string) string {
	switch d.Name() {
	case dialect.NamePostgres:
		return "COALESCE((" + preferenceAlias + ".notification_preferences::jsonb ->> 'pushEnabled')::boolean, TRUE)"
	default:
		return "COALESCE(json_extract(" + preferenceAlias + ".notification_preferences, '$.pushEnabled'), 1) <> 0"
	}
}
