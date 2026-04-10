package models

// PushSubscription represents a Web Push subscription stored per browser/device.
type PushSubscription struct {
	ID        int64    `json:"id"`
	Endpoint  string   `json:"endpoint"`
	KeyP256dh string   `json:"keyP256dh"`
	KeyAuth   string   `json:"keyAuth"`
	UserAgent string   `json:"userAgent,omitempty"`
	CreatedAt UnixTime `json:"createdAt"`
}
