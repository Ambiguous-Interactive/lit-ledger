package api

import (
	"fmt"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/services"
)

// ListResponse is the JSON envelope for paginated list endpoints.
type ListResponse[T any] struct {
	Data []T          `json:"data"`
	Meta ListMetadata `json:"meta"`
}

// ListMetadata contains pagination metadata.
type ListMetadata struct {
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// ItemResponse is the JSON envelope for single-item endpoints.
type ItemResponse[T any] struct {
	Data T `json:"data"`
}

// IDPayload is a reusable single-item payload for ID-only responses.
type IDPayload struct {
	ID int64 `json:"id"`
}

// StatusPayload is a reusable single-item payload for simple status responses.
type StatusPayload struct {
	Status string `json:"status"`
}

// CountPayload is a reusable single-item payload for simple count responses.
type CountPayload struct {
	Count int `json:"count"`
}

// PublicKeyPayload is a reusable single-item payload for public-key responses.
type PublicKeyPayload struct {
	PublicKey string `json:"publicKey"`
}

const (
	// DefaultLimit is the default number of items per page.
	DefaultLimit = 20
	// MaxLimit is the maximum allowed number of items per page.
	MaxLimit = 1000
)

// parseID parses a path parameter as an int64. It returns a ValidationError
// if the value is missing or not a valid integer.
func parseID(c echo.Context, param string) (int64, error) {
	raw := c.Param(param)
	if raw == "" {
		return 0, &services.ValidationError{Field: param, Message: "is required"}
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, &services.ValidationError{Field: param, Message: "must be a valid integer"}
	}
	if id <= 0 {
		return 0, &services.ValidationError{Field: param, Message: "must be a positive integer"}
	}
	return id, nil
}

// parsePagination reads limit and offset query parameters, applying defaults
// and clamping to safe bounds. Invalid values are treated as missing to keep
// handlers resilient and return consistent pagination behavior.
func parsePagination(c echo.Context) (limit, offset int) {
	limit = DefaultLimit
	offset = 0

	if v := c.QueryParam("limit"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}

	if v := c.QueryParam("offset"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	return limit, offset
}

// parseWindowedPagination validates offset/limit against a capped fetch window.
// It is intended for endpoints that must over-fetch in-memory and cannot query
// arbitrary offsets directly from their backing provider.
//
// Callers should pass a windowSize that is at least MaxLimit because
// parsePagination already clamps limit to MaxLimit.
//
// Invariant enforced: offset + limit <= windowSize.
func parseWindowedPagination(c echo.Context, windowSize int, endpoint string) (limit, offset, fetchLimit int, err error) {
	if windowSize <= 0 {
		c.Logger().Errorf(
			"invalid pagination window configuration: endpoint=%s windowSize=%d",
			endpoint,
			windowSize,
		)
		return 0, 0, 0, fmt.Errorf("invalid pagination window size %d for endpoint %s", windowSize, endpoint)
	}

	limit, offset = parsePagination(c)

	if limit > windowSize {
		c.Logger().Warnf(
			"pagination limit exceeds window: endpoint=%s limit=%d windowSize=%d",
			endpoint,
			limit,
			windowSize,
		)
		return 0, 0, 0, &services.ValidationError{
			Field: "limit",
			Message: fmt.Sprintf(
				"must be <= %d for this endpoint",
				windowSize,
			),
		}
	}

	// Convert the invariant into an offset bound for stable validation messaging.
	maxOffset := windowSize - limit
	if maxOffset < 0 {
		maxOffset = 0
	}

	if offset > maxOffset {
		c.Logger().Warnf(
			"pagination window exceeded: endpoint=%s limit=%d offset=%d maxOffset=%d windowSize=%d",
			endpoint,
			limit,
			offset,
			maxOffset,
			windowSize,
		)
		return 0, 0, 0, &services.ValidationError{
			Field: "offset",
			Message: fmt.Sprintf(
				"must be <= %d when limit=%d for this endpoint (window capped at %d)",
				maxOffset,
				limit,
				windowSize,
			),
		}
	}

	return limit, offset, limit + offset, nil
}

// paginateSlice applies offset/limit pagination to a slice and returns the
// paged data plus metadata describing the full collection and page inputs.
func paginateSlice[T any](items []T, limit, offset int) ([]T, ListMetadata) {
	if limit < 0 {
		limit = 0
	}
	if offset < 0 {
		offset = 0
	}
	originalOffset := offset

	total := len(items)
	// Clamp offset to avoid out-of-bounds slicing while preserving requested
	// pagination metadata for client consistency.
	if offset > total {
		offset = total
	}

	end := offset + limit
	if end > total {
		end = total
	}

	return items[offset:end], ListMetadata{
		Total:  total,
		Limit:  limit,
		Offset: originalOffset,
	}
}
