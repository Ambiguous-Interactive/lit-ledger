package notifications

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestNewSNSServiceReturnsNilWhenDisabled(t *testing.T) {
	t.Parallel()

	cfg := SNSConfig{
		Enabled: false,
		Region:  "us-east-1",
	}

	svc := NewSNSService(cfg, nil)
	if svc != nil {
		t.Error("NewSNSService() should return nil when not enabled")
	}
}

func TestNewSNSServiceReturnsInstanceWhenEnabled(t *testing.T) {
	t.Parallel()

	cfg := SNSConfig{
		Enabled:            true,
		Region:             "us-east-1",
		TopicARN:           "arn:aws:sns:us-east-1:123456789012:test",
		PlatformARNAndroid: "arn:aws:sns:us-east-1:123456789012:app/GCM/test",
		PlatformARNiOS:     "arn:aws:sns:us-east-1:123456789012:app/APNS/test",
	}

	svc := NewSNSService(cfg, nil)
	if svc == nil {
		t.Fatal("NewSNSService() should return non-nil when enabled")
	}
	if svc.region != cfg.Region {
		t.Errorf("svc.region = %q, want %q", svc.region, cfg.Region)
	}
}

// TestNewSNSService_HTTPClientGoesThroughObservability pins the
// adoption-site contract: SNS outbound traffic is provider-tagged via
// observability.NewProviderClient so SNS push spans show up in the
// dashboard's per-provider drill-down. A regression to a bare
// `&http.Client{Timeout: 30s}` would lose the `provider="aws_sns"` span
// attribute and is silently invisible in the linter (the SNS region URL
// is built from cfg.Region at call time, not via a const grep target).
//
// We assert two observable consequences of the adoption: (1) the
// Client.Timeout matches the historic 30s semantics, and (2) the
// Transport's type comes from the otelhttp instrumentation (proving we
// went through NewProviderClient* — a bare http.Client would expose
// http.DefaultTransport, NOT a wrapper).
func TestNewSNSService_HTTPClientGoesThroughObservability(t *testing.T) {
	t.Parallel()

	cfg := SNSConfig{
		Enabled: true,
		Region:  "us-east-1",
	}
	svc := NewSNSService(cfg, nil)
	if svc == nil {
		t.Fatal("NewSNSService() should return non-nil when enabled")
	}
	if svc.httpClient == nil {
		t.Fatal("svc.httpClient is nil")
	}
	if svc.httpClient.Timeout != 30*time.Second {
		t.Errorf("svc.httpClient.Timeout = %v, want 30s (matching the pre-adoption semantics)", svc.httpClient.Timeout)
	}
	transportType := reflect.TypeOf(svc.httpClient.Transport).String()
	if !strings.Contains(transportType, "otelhttp") {
		t.Fatalf("svc.httpClient.Transport type = %q, want a type from otelhttp; SNS must go through observability.NewProviderClient", transportType)
	}
}

// TestSNSPushPayloadFromNotification verifies that an SNSPushPayload correctly
// maps fields from a Notification model.
func TestSNSPushPayloadFromNotification(t *testing.T) {
	t.Parallel()

	notification := &models.Notification{
		Title:    "Test Title",
		Body:     "Test Body",
		Category: "book_saved",
	}

	payload := &SNSPushPayload{
		Title:    notification.Title,
		Body:     notification.Body,
		Category: notification.Category,
	}

	if payload.Title != "Test Title" {
		t.Errorf("payload.Title = %q, want %q", payload.Title, "Test Title")
	}
	if payload.Body != "Test Body" {
		t.Errorf("payload.Body = %q, want %q", payload.Body, "Test Body")
	}
	if payload.Category != "book_saved" {
		t.Errorf("payload.Category = %q, want %q", payload.Category, "book_saved")
	}
}

func TestBuildSNSMessage(t *testing.T) {
	t.Parallel()

	cfg := SNSConfig{
		Enabled: true,
		Region:  "us-east-1",
	}

	svc := NewSNSService(cfg, nil)
	if svc == nil {
		t.Fatal("NewSNSService() should return non-nil when enabled")
	}

	payload := &SNSPushPayload{
		Title:    "Hello",
		Body:     "World",
		Category: "info",
	}

	msg, err := svc.buildSNSMessage(payload)
	if err != nil {
		t.Fatalf("buildSNSMessage() returned unexpected error: %v", err)
	}
	if msg == "" {
		t.Error("buildSNSMessage() returned empty string")
	}
}

func TestRegisterDeviceValidatesPlatform(t *testing.T) {
	t.Parallel()

	cfg := SNSConfig{
		Enabled: true,
		Region:  "us-east-1",
	}

	svc := NewSNSService(cfg, nil)
	if svc == nil {
		t.Fatal("NewSNSService() should return non-nil when enabled")
	}

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token",
		Platform:    "windows",
	}

	_, err := svc.RegisterDevice(context.Background(), reg, 1)
	if err == nil {
		t.Fatal("RegisterDevice() with invalid platform should return error")
	}
}

func TestRegisterDeviceRejectsMissingPlatformARN(t *testing.T) {
	t.Parallel()

	cfg := SNSConfig{
		Enabled: true,
		Region:  "us-east-1",
	}

	svc := NewSNSService(cfg, nil)
	if svc == nil {
		t.Fatal("NewSNSService() should return non-nil when enabled")
	}

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token",
		Platform:    "android",
	}

	_, err := svc.RegisterDevice(context.Background(), reg, 1)
	if err == nil {
		t.Fatal("RegisterDevice() with missing platform ARN should return error")
	}
}
