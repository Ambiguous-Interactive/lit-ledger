package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	webpush "github.com/SherClockHolmes/webpush-go"
)

const (
	vapidPublicKeyConfig  = "vapid_public_key"
	vapidPrivateKeyConfig = "vapid_private_key"
	vapidSubject          = "mailto:admin@lit-ledger.local"
)

// WebPushService manages VAPID keys and sends Web Push notifications.
type WebPushService struct {
	subRepo    *db.PushSubscriptionRepository
	configRepo *db.ConfigRepository
	vapidMu    sync.Mutex
	logger     *slog.Logger
}

// NewWebPushService creates a new WebPushService.
func NewWebPushService(subRepo *db.PushSubscriptionRepository, configRepo *db.ConfigRepository) *WebPushService {
	return &WebPushService{
		subRepo:    subRepo,
		configRepo: configRepo,
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place.
func (s *WebPushService) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// VAPIDKeys holds the VAPID key pair.
type VAPIDKeys struct {
	PublicKey  string
	PrivateKey string
}

// EnsureVAPIDKeys retrieves or generates the VAPID key pair. If keys are
// already stored in app_config they are returned directly; otherwise a new
// P-256 key pair is generated and persisted.
func (s *WebPushService) EnsureVAPIDKeys(ctx context.Context) (*VAPIDKeys, error) {
	s.vapidMu.Lock()
	defer s.vapidMu.Unlock()

	pub, err := s.configRepo.Get(ctx, vapidPublicKeyConfig)
	if err == nil {
		priv, privErr := s.configRepo.Get(ctx, vapidPrivateKeyConfig)
		if privErr == nil {
			return &VAPIDKeys{PublicKey: pub.Value, PrivateKey: priv.Value}, nil
		}
		if !errors.Is(privErr, db.ErrNotFound) {
			return nil, fmt.Errorf("fetching VAPID private key: %w", privErr)
		}
	} else if !errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("fetching VAPID public key: %w", err)
	}

	privB64, pubB64, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return nil, fmt.Errorf("generating VAPID key: %w", err)
	}

	if err := s.configRepo.Set(ctx, vapidPublicKeyConfig, pubB64); err != nil {
		return nil, fmt.Errorf("storing VAPID public key: %w", err)
	}
	if err := s.configRepo.Set(ctx, vapidPrivateKeyConfig, privB64); err != nil {
		return nil, fmt.Errorf("storing VAPID private key: %w", err)
	}

	return &VAPIDKeys{PublicKey: pubB64, PrivateKey: privB64}, nil
}

// GetVAPIDPublicKey returns the public VAPID key for use by the frontend.
func (s *WebPushService) GetVAPIDPublicKey(ctx context.Context) (string, error) {
	keys, err := s.EnsureVAPIDKeys(ctx)
	if err != nil {
		return "", err
	}
	return keys.PublicKey, nil
}

// Subscribe stores a new push subscription owned by the given user. If a
// subscription with the same endpoint already exists it is replaced: the global
// DeleteByEndpoint is intentional because a push endpoint is globally unique and
// may be re-owned when a different user subscribes the same browser.
func (s *WebPushService) Subscribe(ctx context.Context, sub *models.PushSubscription, userID int64) (int64, error) {
	// Delete existing subscription for same endpoint (re-subscribe / re-own).
	_ = s.subRepo.DeleteByEndpoint(ctx, sub.Endpoint)
	return s.subRepo.Create(ctx, sub, userID)
}

// UnsubscribeForUser removes a push subscription by endpoint, scoped to the
// owning user, so one user cannot unsubscribe another user's subscription. It
// returns db.ErrNotFound when no subscription matches both the endpoint and the
// user.
func (s *WebPushService) UnsubscribeForUser(ctx context.Context, endpoint string, userID int64) error {
	return s.subRepo.DeleteByEndpointAndUser(ctx, endpoint, userID)
}

// ListSubscriptionsForUser returns the push subscriptions owned by the given
// user.
func (s *WebPushService) ListSubscriptionsForUser(ctx context.Context, userID int64) ([]models.PushSubscription, error) {
	return s.subRepo.ListByUser(ctx, userID)
}

// PushPayload is the JSON payload sent in a web push notification.
type PushPayload struct {
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Icon     string `json:"icon,omitempty"`
	URL      string `json:"url,omitempty"`
	Category string `json:"category,omitempty"`
}

// SendNotification sends a web push notification to all subscriptions owned by
// active users whose push notification preference is enabled. This is retained
// for explicit operator/test-push flows; persisted Notification fan-out should
// use SendNotificationFromModel so library/SYSTEM audience rules are applied.
func (s *WebPushService) SendNotification(ctx context.Context, payload *PushPayload) error {
	subs, err := s.subRepo.ListPushEnabled(ctx)
	if err != nil {
		return fmt.Errorf("listing push-enabled subscriptions: %w", err)
	}
	return s.sendNotificationToSubscriptions(ctx, payload, subs)
}

func (s *WebPushService) sendNotificationToSubscriptions(ctx context.Context, payload *PushPayload, subs []models.PushSubscription) error {
	keys, err := s.EnsureVAPIDKeys(ctx)
	if err != nil {
		return fmt.Errorf("getting VAPID keys: %w", err)
	}

	if len(subs) == 0 {
		return nil
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshaling push payload: %w", err)
	}

	var sendErrors []error
	for _, sub := range subs {
		wpSub := &webpush.Subscription{
			Endpoint: sub.Endpoint,
			Keys: webpush.Keys{
				P256dh: sub.KeyP256dh,
				Auth:   sub.KeyAuth,
			},
		}

		resp, err := webpush.SendNotification(data, wpSub, &webpush.Options{
			Subscriber:      vapidSubject,
			VAPIDPublicKey:  keys.PublicKey,
			VAPIDPrivateKey: keys.PrivateKey,
			TTL:             86400,
			Urgency:         webpush.UrgencyNormal,
		})
		if err != nil {
			sendErrors = append(sendErrors, fmt.Errorf("sending to %s: %w", sub.Endpoint, err))
			continue
		}

		// If endpoint returns 404 or 410 (Gone), the subscription is stale.
		if resp.StatusCode == 404 || resp.StatusCode == 410 {
			s.logger.Info("removing stale push subscription",
				slog.String("endpoint", sub.Endpoint),
				slog.Int("status", resp.StatusCode),
			)
			_ = s.subRepo.DeleteByEndpoint(ctx, sub.Endpoint)
		}
		if err := resp.Body.Close(); err != nil {
			sendErrors = append(sendErrors, fmt.Errorf("closing response for %s: %w", sub.Endpoint, err))
			continue
		}
	}

	if len(sendErrors) > 0 {
		return fmt.Errorf("failed to send to %d/%d subscribers", len(sendErrors), len(subs))
	}
	return nil
}

// SendNotificationFromModel converts a Notification model to a PushPayload and
// sends it only to the notification's authorized audience. SYSTEM notifications
// (nil LibraryID) go to active instance admins; library-scoped notifications go
// to active instance admins and active members of that library.
func (s *WebPushService) SendNotificationFromModel(ctx context.Context, n *models.Notification) error {
	subs, err := s.subRepo.ListPushEnabledForNotification(ctx, n.LibraryID)
	if err != nil {
		return fmt.Errorf("listing push-enabled subscriptions for notification: %w", err)
	}
	payload := &PushPayload{
		Title:    n.Title,
		Body:     n.Body,
		Category: n.Category,
	}
	return s.sendNotificationToSubscriptions(ctx, payload, subs)
}
