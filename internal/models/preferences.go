package models

// Preference enum values. These are the canonical, client-facing string values
// stored in the typed preference structs and validated in the service layer
// (so the ValidationError messages can stay string literals — see Rule 15).
const (
	// PreferenceThemeSystem follows the operating-system / browser theme.
	PreferenceThemeSystem = "system"
	// PreferenceThemeLight forces the light theme.
	PreferenceThemeLight = "light"
	// PreferenceThemeDark forces the dark theme.
	PreferenceThemeDark = "dark"

	// PreferenceBookViewGrid renders the book browse view as a grid.
	PreferenceBookViewGrid = "grid"
	// PreferenceBookViewList renders the book browse view as a list.
	PreferenceBookViewList = "list"
)

// NotificationPreferences controls per-user notification delivery channels.
type NotificationPreferences struct {
	// EmailEnabled toggles delivery of notifications over email.
	EmailEnabled bool `json:"emailEnabled"`
	// PushEnabled toggles delivery of web/native push notifications.
	PushEnabled bool `json:"pushEnabled"`
	// RecommendationsEnabled toggles delivery of recommendation notifications.
	RecommendationsEnabled bool `json:"recommendationsEnabled"`
}

// ReadingPreferences controls per-user reading/browse UX.
type ReadingPreferences struct {
	// Theme is the UI theme: one of PreferenceThemeSystem, PreferenceThemeLight,
	// or PreferenceThemeDark.
	Theme string `json:"theme"`
	// DefaultBookView is the default book browse layout: one of
	// PreferenceBookViewGrid or PreferenceBookViewList.
	DefaultBookView string `json:"defaultBookView"`
}

// UserPreferences aggregates a user's preference namespaces. CreatedAt and
// UpdatedAt are populated from the user_preferences row's timestamps; both are
// zero for the default (no-row) preferences returned by DefaultUserPreferences.
type UserPreferences struct {
	NotificationPreferences NotificationPreferences `json:"notificationPreferences"`
	ReadingPreferences      ReadingPreferences      `json:"readingPreferences"`
	CreatedAt               UnixTime                `json:"createdAt"`
	UpdatedAt               UnixTime                `json:"updatedAt"`
}

// DefaultNotificationPreferences returns the default notification preferences:
// every delivery channel enabled.
func DefaultNotificationPreferences() NotificationPreferences {
	return NotificationPreferences{
		EmailEnabled:           true,
		PushEnabled:            true,
		RecommendationsEnabled: true,
	}
}

// DefaultReadingPreferences returns the default reading preferences:
// system theme and the grid book view.
func DefaultReadingPreferences() ReadingPreferences {
	return ReadingPreferences{
		Theme:           PreferenceThemeSystem,
		DefaultBookView: PreferenceBookViewGrid,
	}
}

// DefaultUserPreferences returns the default preferences document used when a
// user has no stored preferences row. CreatedAt and UpdatedAt are left zero
// because no row exists yet.
func DefaultUserPreferences() UserPreferences {
	return UserPreferences{
		NotificationPreferences: DefaultNotificationPreferences(),
		ReadingPreferences:      DefaultReadingPreferences(),
	}
}

// ValidThemes returns the allowed Theme values, in canonical order.
func ValidThemes() []string {
	return []string{PreferenceThemeSystem, PreferenceThemeLight, PreferenceThemeDark}
}

// ValidBookViews returns the allowed DefaultBookView values, in canonical order.
func ValidBookViews() []string {
	return []string{PreferenceBookViewGrid, PreferenceBookViewList}
}
