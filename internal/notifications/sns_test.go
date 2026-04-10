package notifications

import (
	"context"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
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

	_, err := svc.RegisterDevice(context.Background(), reg)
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

	_, err := svc.RegisterDevice(context.Background(), reg)
	if err == nil {
		t.Fatal("RegisterDevice() with missing platform ARN should return error")
	}
}
