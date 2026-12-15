package notifications

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// SNSConfig holds configuration for the AWS SNS push notification service.
type SNSConfig struct {
	Enabled            bool
	Region             string
	TopicARN           string
	PlatformARNAndroid string
	PlatformARNiOS     string
}

// SNSService manages mobile push notifications through AWS SNS.
type SNSService struct {
	httpClient         *http.Client
	region             string
	topicARN           string
	platformARNAndroid string
	platformARNiOS     string
	deviceRepo         *db.DeviceRegistrationRepository
	logger             *slog.Logger
}

// NewSNSService creates a new SNSService. Returns nil if SNS is not enabled.
func NewSNSService(cfg SNSConfig, deviceRepo *db.DeviceRegistrationRepository) *SNSService {
	if !cfg.Enabled {
		return nil
	}

	return &SNSService{
		// All outbound HTTP to AWS SNS regional endpoints flows through
		// observability.NewProviderClientWithTimeout so the resulting
		// OTel span carries provider="aws_sns" and the dashboard's
		// per-provider drill-down picks up SNS pushes alongside other
		// external integrations. The 30s timeout matches the prior
		// `&http.Client{Timeout: 30s}` semantics verbatim.
		httpClient:         observability.NewProviderClientWithTimeout("aws_sns", nil, 30*time.Second),
		region:             cfg.Region,
		topicARN:           cfg.TopicARN,
		platformARNAndroid: cfg.PlatformARNAndroid,
		platformARNiOS:     cfg.PlatformARNiOS,
		deviceRepo:         deviceRepo,
		logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place.
func (s *SNSService) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// RegisterDevice creates a platform endpoint in AWS SNS and stores the
// registration owned by the given user.
func (s *SNSService) RegisterDevice(ctx context.Context, reg *models.DeviceRegistration, userID int64) (int64, error) {
	if reg.Platform != "android" && reg.Platform != "ios" {
		return 0, fmt.Errorf("invalid platform %q: must be android or ios", reg.Platform)
	}

	platformARN := s.platformARNAndroid
	if reg.Platform == "ios" {
		platformARN = s.platformARNiOS
	}

	if platformARN == "" {
		return 0, fmt.Errorf("no platform ARN configured for %s", reg.Platform)
	}

	params := url.Values{
		"Action":                 {"CreatePlatformEndpoint"},
		"PlatformApplicationArn": {platformARN},
		"Token":                  {reg.DeviceToken},
	}

	respBody, err := s.callSNS(ctx, params)
	if err != nil {
		return 0, fmt.Errorf("creating SNS platform endpoint: %w", err)
	}

	var createResp createPlatformEndpointResponse
	if err := xml.Unmarshal(respBody, &createResp); err != nil {
		return 0, fmt.Errorf("parsing CreatePlatformEndpoint response: %w", err)
	}

	reg.SNSEndpointARN = createResp.Result.EndpointARN

	id, err := s.deviceRepo.Create(ctx, reg, userID)
	if err != nil {
		return 0, fmt.Errorf("storing device registration: %w", err)
	}

	return id, nil
}

// SNSPushPayload is the JSON payload sent in an SNS push notification.
type SNSPushPayload struct {
	Title    string `json:"title"`
	Body     string `json:"body,omitempty"`
	Category string `json:"category,omitempty"`
}

// SendNotification publishes a push notification to all registered device
// endpoints owned by active users whose push notification preference is enabled.
// This is retained for explicit operator/test-push flows; persisted
// Notification fan-out should use SendNotificationFromModel so library/SYSTEM
// audience rules are applied.
func (s *SNSService) SendNotification(ctx context.Context, payload *SNSPushPayload) error {
	devices, err := s.deviceRepo.ListPushEnabled(ctx)
	if err != nil {
		return fmt.Errorf("listing push-enabled device registrations: %w", err)
	}
	return s.sendNotificationToDevices(ctx, payload, devices)
}

func (s *SNSService) sendNotificationToDevices(ctx context.Context, payload *SNSPushPayload, devices []models.DeviceRegistration) error {
	if len(devices) == 0 {
		return nil
	}

	message, err := s.buildSNSMessage(payload)
	if err != nil {
		return fmt.Errorf("building SNS message: %w", err)
	}

	var sendErrors []error
	var attempted int
	for _, dev := range devices {
		if dev.SNSEndpointARN == "" {
			continue
		}
		attempted++

		params := url.Values{
			"Action":           {"Publish"},
			"TargetArn":        {dev.SNSEndpointARN},
			"Message":          {message},
			"MessageStructure": {"json"},
		}

		if _, err := s.callSNS(ctx, params); err != nil {
			sendErrors = append(sendErrors, fmt.Errorf("publishing to %s: %w", dev.SNSEndpointARN, err))
		}
	}

	if len(sendErrors) > 0 {
		return fmt.Errorf("failed to send to %d/%d attempted devices (total: %d)", len(sendErrors), attempted, len(devices))
	}
	return nil
}

// SendNotificationFromModel converts a Notification model to an SNS push payload
// and sends it only to the notification's authorized audience. SYSTEM
// notifications (nil LibraryID) go to active instance admins; library-scoped
// notifications go to active instance admins and active members of that library.
func (s *SNSService) SendNotificationFromModel(ctx context.Context, n *models.Notification) error {
	devices, err := s.deviceRepo.ListPushEnabledForNotification(ctx, n.LibraryID)
	if err != nil {
		return fmt.Errorf("listing push-enabled device registrations for notification: %w", err)
	}
	payload := &SNSPushPayload{
		Title:    n.Title,
		Body:     n.Body,
		Category: n.Category,
	}
	return s.sendNotificationToDevices(ctx, payload, devices)
}

// ListDevicesForUser returns the devices registered by the given user.
func (s *SNSService) ListDevicesForUser(ctx context.Context, userID int64) ([]models.DeviceRegistration, error) {
	return s.deviceRepo.ListByUser(ctx, userID)
}

// DeleteDeviceForUser removes a device registration by ID, scoped to the owning
// user, deleting the SNS endpoint first (best effort). It returns db.ErrNotFound
// when the device does not exist or belongs to another user, so one user cannot
// delete another user's device.
func (s *SNSService) DeleteDeviceForUser(ctx context.Context, id, userID int64) error {
	reg, err := s.deviceRepo.GetByIDForUser(ctx, id, userID)
	if err != nil {
		return fmt.Errorf("looking up device registration: %w", err)
	}

	if reg.SNSEndpointARN != "" {
		params := url.Values{
			"Action":      {"DeleteEndpoint"},
			"EndpointArn": {reg.SNSEndpointARN},
		}
		if _, err := s.callSNS(ctx, params); err != nil {
			s.logger.Warn("sns: failed to delete endpoint",
				slog.String("endpoint_arn", reg.SNSEndpointARN),
				slog.Any("err", err),
			)
		}
	}

	return s.deviceRepo.DeleteByIDForUser(ctx, id, userID)
}

func (s *SNSService) buildSNSMessage(payload *SNSPushPayload) (string, error) {
	defaultMsg, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshaling default payload: %w", err)
	}

	gcmPayload := map[string]any{
		"notification": map[string]string{
			"title": payload.Title,
			"body":  payload.Body,
		},
	}
	if payload.Category != "" {
		gcmPayload["data"] = map[string]string{"category": payload.Category}
	}
	gcmMsg, err := json.Marshal(gcmPayload)
	if err != nil {
		return "", fmt.Errorf("marshaling GCM payload: %w", err)
	}

	apnsPayload := map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{
				"title": payload.Title,
				"body":  payload.Body,
			},
			"sound": "default",
		},
	}
	if payload.Category != "" {
		apnsPayload["aps"].(map[string]any)["category"] = payload.Category
	}
	apnsMsg, err := json.Marshal(apnsPayload)
	if err != nil {
		return "", fmt.Errorf("marshaling APNS payload: %w", err)
	}

	snsMessage := map[string]string{
		"default":      string(defaultMsg),
		"GCM":          string(gcmMsg),
		"APNS":         string(apnsMsg),
		"APNS_SANDBOX": string(apnsMsg),
	}

	result, err := json.Marshal(snsMessage)
	if err != nil {
		return "", fmt.Errorf("marshaling SNS message: %w", err)
	}
	return string(result), nil
}

func (s *SNSService) callSNS(ctx context.Context, params url.Values) ([]byte, error) {
	accessKey := os.Getenv("AWS_ACCESS_KEY_ID")
	secretKey := os.Getenv("AWS_SECRET_ACCESS_KEY")
	sessionToken := os.Getenv("AWS_SESSION_TOKEN")

	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("AWS credentials not configured (AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY required)")
	}

	endpoint := fmt.Sprintf("https://sns.%s.amazonaws.com", s.region)
	body := params.Encode()

	now := time.Now().UTC()
	dateStamp := now.Format("20060102")
	amzDate := now.Format("20060102T150405Z")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("creating SNS request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Host", req.URL.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	if sessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", sessionToken)
	}

	authHeader := s.signV4(req, body, dateStamp, amzDate, accessKey, secretKey, sessionToken)
	req.Header.Set("Authorization", authHeader)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sending SNS request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("reading SNS response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("SNS request failed with status %d: %s", resp.StatusCode, string(respBody))
	}

	return respBody, nil
}

func (s *SNSService) signV4(req *http.Request, body string, dateStamp, amzDate, accessKey, secretKey, sessionToken string) string {
	service := "sns"

	// Step 1: canonical request
	canonicalHeaders, signedHeaders := buildCanonicalHeaders(req, sessionToken)

	bodyHash := sha256Hex(body)
	canonicalRequest := strings.Join([]string{
		req.Method,
		"/",
		"",
		canonicalHeaders,
		signedHeaders,
		bodyHash,
	}, "\n")

	// Step 2: string to sign
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, s.region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex(canonicalRequest),
	}, "\n")

	// Step 3: signing key
	signingKey := deriveSigningKey(secretKey, dateStamp, s.region, service)

	// Step 4: signature
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))

	return fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, credentialScope, signedHeaders, signature)
}

func buildCanonicalHeaders(req *http.Request, sessionToken string) (string, string) {
	headers := map[string]string{
		"content-type": req.Header.Get("Content-Type"),
		"host":         req.URL.Host,
		"x-amz-date":   req.Header.Get("X-Amz-Date"),
	}
	if sessionToken != "" {
		headers["x-amz-security-token"] = sessionToken
	}

	var keys []string
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonicalParts []string
	for _, k := range keys {
		canonicalParts = append(canonicalParts, k+":"+headers[k]+"\n")
	}

	return strings.Join(canonicalParts, ""), strings.Join(keys, ";")
}

func sha256Hex(data string) string {
	h := sha256.Sum256([]byte(data))
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func deriveSigningKey(secretKey, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}

// createPlatformEndpointResponse represents the XML response from CreatePlatformEndpoint.
type createPlatformEndpointResponse struct {
	XMLName xml.Name                     `xml:"CreatePlatformEndpointResponse"`
	Result  createPlatformEndpointResult `xml:"CreatePlatformEndpointResult"`
}

type createPlatformEndpointResult struct {
	EndpointARN string `xml:"EndpointArn"`
}
