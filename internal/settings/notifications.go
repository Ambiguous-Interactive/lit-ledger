package settings

// VAPID keypair used to authenticate Web Push notifications. The keys
// are auto-generated on first use by internal/notifications/webpush.go
// and the operator never edits them. "Reset" semantics is "rotate the
// keypair," which only the notifications subsystem can do safely (a
// naive overwrite would orphan active subscriptions encrypted under the
// old keypair). Resetable=false; rotation flows through a dedicated API
// in a later phase.
func init() {
	MustRegisterAll(
		Setting{
			Key:         "vapid_public_key",
			Kind:        KindString,
			Group:       "Notifications",
			Label:       "VAPID public key",
			Description: "Auto-generated public half of the VAPID key pair used to authenticate Web Push notifications.",
			Default:     nil,
			Surfaced:    false,
			Resetable:   false,
			Sensitivity: SensRedactInList,
		},
		Setting{
			Key:         "vapid_private_key",
			Kind:        KindString,
			Group:       "Notifications",
			Label:       "VAPID private key",
			Description: "Auto-generated private half of the VAPID key pair used to authenticate Web Push notifications.",
			Default:     nil,
			Surfaced:    false,
			Resetable:   false,
			Sensitivity: SensSecret,
		},
	)
}
