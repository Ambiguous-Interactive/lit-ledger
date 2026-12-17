package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestRegisteredEventsStreamStopsAfterRevocation(t *testing.T) {
	t.Parallel()

	for _, revoke := range []string{"session", "membership"} {
		t.Run(revoke, func(t *testing.T) {
			t.Parallel()

			database := newTestIdentityAPIURLDB(t)
			ctx := t.Context()
			sessionToken := "events-stream-test-session"
			hash, err := models.HashSessionToken(sessionToken)
			if err != nil {
				t.Fatal(err)
			}
			userID, err := db.NewUserRepository(database).Create(ctx, &models.User{
				DisplayName: "Stream Reader",
				Status:      models.UserStatusActive,
			})
			if err != nil {
				t.Fatal(err)
			}
			sessions := db.NewSessionRepository(database)
			if _, err := sessions.Create(ctx, &models.Session{
				UserID:    userID,
				TokenHash: hash,
				ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
			}); err != nil {
				t.Fatal(err)
			}
			memberships := db.NewLibraryMembershipRepository(database)
			membership := &models.LibraryMembership{
				UserID:    userID,
				LibraryID: models.DefaultLibraryID,
				Role:      models.InvitationRoleReader,
			}
			if err := memberships.Upsert(ctx, membership); err != nil {
				t.Fatal(err)
			}
			bus := eventbus.New()
			t.Cleanup(bus.Close)
			e := echo.New()
			e.HTTPErrorHandler = api.ErrorHandler
			api.RegisterRoutes(e, database, &config.Config{}, nil, nil, bus, nil)
			server := httptest.NewServer(e)
			t.Cleanup(server.Close)

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events?topics=loans", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+sessionToken)
			_, frames := testutil.OpenSSEStream(t, server.Client(), req)
			testutil.WaitForSSEFrameContaining(t, frames, time.Second, "keepalive", "stream ready")
			evt := eventbus.MustNewEvent(eventbus.TopicLoans, eventbus.ActionUpdated)
			bus.Publish(ctx, evt)
			testutil.WaitForSSEFrameContaining(t, frames, time.Second, "event: loans", "authorized loan event")

			now := models.Now()
			if revoke == "session" {
				err = sessions.Revoke(ctx, hash, now)
			} else {
				membership.Role = models.InvitationRoleRevoked
				membership.RevokedAt = &now
				err = memberships.Upsert(ctx, membership)
			}
			if err != nil {
				t.Fatal(err)
			}
			bus.Publish(ctx, evt)
			select {
			case frame, open := <-frames:
				if open {
					t.Fatalf("revoked %s received another frame: %q", revoke, frame)
				}
			case <-time.After(time.Second):
				t.Fatalf("stream stayed open after %s revocation and a loan event", revoke)
			}
		})
	}
}

// TestEventsHandlerStreamDeliversPublishedEvent verifies that an event
// published to the bus while a client is subscribed reaches the client
// over SSE within 1 second. The test goes through a real *httptest.Server
// (not echo's in-memory ServeHTTP) so the request hot path includes the
// http.Flusher fan-out the production handler depends on.
func TestEventsHandlerStreamDeliversPublishedEvent(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	resp, frames := openEventsStream(t, server.URL+"/api/events?topics=books")
	t.Cleanup(func() { _ = resp.Body.Close() })

	// Wait for the initial keepalive before publishing. The subscribe path is
	// synchronous on the server, but the SSE response only flushes headers after
	// Subscribe returns, so reading the keepalive proves the subscription is live.
	select {
	case frame := <-frames:
		if !strings.Contains(frame, "keepalive") {
			t.Fatalf("expected initial keepalive frame, got %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial keepalive frame")
	}

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionCreated,
		eventbus.WithResource("book", "42"),
	))

	select {
	case frame := <-frames:
		if !strings.Contains(frame, "event: books") {
			t.Fatalf("expected event frame for topic books, got %q", frame)
		}
		if !strings.Contains(frame, "\"action\":\"created\"") {
			t.Fatalf("expected action=created in payload, got %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event frame")
	}
}

// TestEventsHandlerStreamRejectsUnknownTopic asserts that an unknown topic
// returns 400 with a structured ValidationError. The handler must NOT open
// a long-lived SSE connection on bad input.
func TestEventsHandlerStreamRejectsUnknownTopic(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	resp, err := http.Get(server.URL + "/api/events?topics=does-not-exist")
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	body, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(body, &errResp); err != nil {
		t.Fatalf("decode error response %q: %v", string(body), err)
	}
	if errResp.Error.Code != http.StatusBadRequest {
		t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
	}
	if !strings.Contains(errResp.Error.Message, "topics") {
		t.Fatalf("error.message = %q, want contains \"topics\"", errResp.Error.Message)
	}
}

// TestEventsHandlerStreamNoTopicsSubscribesToAll asserts that a request
// without ?topics= receives events on every topic.
func TestEventsHandlerStreamNoTopicsSubscribesToAll(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	resp, frames := openEventsStream(t, server.URL+"/api/events")
	t.Cleanup(func() { _ = resp.Body.Close() })

	// Drain the initial keepalive.
	select {
	case <-frames:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial keepalive frame")
	}

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
	))

	select {
	case frame := <-frames:
		if !strings.Contains(frame, "event: jobs") {
			t.Fatalf("expected event frame for topic jobs, got %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event frame on the all-topics subscription")
	}
}

// TestEventsHandlerStreamCancellationClosesStream verifies that cancelling
// the request context cleanly tears the SSE goroutine down. The test
// asserts the response body channel closes within a bounded interval — a
// stuck handler would leak the goroutine and timeout.
func TestEventsHandlerStreamCancellationClosesStream(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	server := newEventsTestServer(t, bus)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("client.Do: %v", err)
	}

	// Read the initial keepalive then cancel; the body read must finish promptly.
	reader := bufio.NewReader(resp.Body)
	if _, err := testutil.ReadSSEFrame(reader); err != nil {
		_ = resp.Body.Close()
		t.Fatalf("read initial keepalive: %v", err)
	}
	cancel()

	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, resp.Body)
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("stream read after cancellation: %v", err)
		}
	case <-time.After(2 * time.Second):
		_ = resp.Body.Close()
		t.Fatal("stream did not close within 2s of context cancellation")
	}
	_ = resp.Body.Close()
}

// newEventsTestServer constructs an httptest.Server with a real Echo
// instance and the production EventsHandler wiring.
func newEventsTestServer(t *testing.T, bus *eventbus.Bus) *httptest.Server {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	handler := api.NewEventsHandler(bus)
	e.GET("/api/events", handler.Stream)
	return httptest.NewServer(e)
}

// openEventsStream issues GET url and returns the raw response plus a
// channel of SSE frames parsed off the wire. Each "frame" is the bytes
// between two blank lines (the SSE record separator).
func openEventsStream(t *testing.T, url string) (*http.Response, <-chan string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	return testutil.OpenSSEStream(t, http.DefaultClient, req)
}
