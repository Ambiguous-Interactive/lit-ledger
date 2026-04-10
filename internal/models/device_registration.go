package models

// DeviceRegistration represents a mobile device registered for push notifications via AWS SNS.
type DeviceRegistration struct {
	ID             int64    `json:"id"`
	DeviceToken    string   `json:"deviceToken"`
	Platform       string   `json:"platform"` // android, ios
	DeviceName     string   `json:"deviceName,omitempty"`
	SNSEndpointARN string   `json:"snsEndpointArn,omitempty"`
	CreatedAt      UnixTime `json:"createdAt"`
	UpdatedAt      UnixTime `json:"updatedAt"`
}
