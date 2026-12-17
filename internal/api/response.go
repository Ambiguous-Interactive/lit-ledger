package api

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// ListResponse is the JSON envelope for paginated list endpoints.
//
// Contract: when Meta.Limit > 0, handlers MUST ensure
// len(Data) <= Meta.Limit before returning. Downstream callers rely on
// Meta.Limit as an upper bound when sizing buffers and pagination
// controls, and a silent violation of the bound (a service that returned
// more rows than asked for) becomes a resource-amplification surface for
// list endpoints that dispatch to live providers / LLMs. Repository-
// backed endpoints get this for free via SQL LIMIT; endpoints that route
// to live services or in-memory collections must truncate explicitly
// (see paginateSlice, or the handler-level clamp in recommendations.go).
type ListResponse[T any] struct {
	Data []T          `json:"data"`
	Meta ListMetadata `json:"meta"`
}

// ListMetadata contains pagination metadata. Total is the count of items
// the consumer is expected to see for this request (for paged collections
// this is the total across pages; for live list endpoints it is
// consistent with len(Data)). Limit is the upper bound on page size;
// len(Data) MUST NOT exceed Limit when Limit > 0.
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
func parseID(c *echo.Context, param string) (int64, error) {
	raw := c.Param(param)
	if raw == "" {
		return 0, &services.ValidationError{Field: apiValidationField(param), Message: "is required"}
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, &services.ValidationError{Field: apiValidationField(param), Message: "must be a valid integer"}
	}
	if id <= 0 {
		return 0, &services.ValidationError{Field: apiValidationField(param), Message: "must be a positive integer"}
	}
	return id, nil
}

// parsePagination reads limit and offset query parameters, applying defaults
// and clamping to safe bounds. Invalid values are treated as missing to keep
// handlers resilient and return consistent pagination behavior.
func parsePagination(c *echo.Context) (limit, offset int) {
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
func parseWindowedPagination(c *echo.Context, windowSize int, endpoint string) (limit, offset, fetchLimit int, err error) {
	if windowSize <= 0 {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf(
			"invalid pagination window configuration: endpoint=%q windowSize=%d",
			endpoint,
			windowSize,
		))
		return 0, 0, 0, fmt.Errorf("invalid pagination window size %d for endpoint %s", windowSize, endpoint)
	}

	limit, offset = parsePagination(c)

	if limit > windowSize {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"pagination limit exceeds window: endpoint=%q limit=%d windowSize=%d",
			endpoint,
			limit,
			windowSize,
		))
		return 0, 0, 0, &services.ValidationError{
			Field: "limit",
			// windowSize is a compile-time/configured integer with no
			// caller-supplied content; safe to echo.
			Message: clientSafeMessage(fmt.Sprintf(
				"must be <= %d for this endpoint",
				windowSize,
			)),
		}
	}

	// Convert the invariant into an offset bound for stable validation messaging.
	maxOffset := windowSize - limit
	if maxOffset < 0 {
		maxOffset = 0
	}

	if offset > maxOffset {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"pagination window exceeded: endpoint=%q limit=%d offset=%d maxOffset=%d windowSize=%d",
			endpoint,
			limit,
			offset,
			maxOffset,
			windowSize,
		))
		return 0, 0, 0, &services.ValidationError{
			Field: "offset",
			// maxOffset / limit / windowSize are integer scalars derived
			// from handler-side configuration and already-validated input.
			Message: clientSafeMessage(fmt.Sprintf(
				"must be <= %d when limit=%d for this endpoint (window capped at %d)",
				maxOffset,
				limit,
				windowSize,
			)),
		}
	}

	return limit, offset, limit + offset, nil
}

// rejectOffsetParam returns a ValidationError if the caller supplied a
// non-zero or malformed `offset` query parameter. List endpoints that
// hard-code Meta.Offset=0 must call this at entry so clients sending
// ?offset=N receive an explicit error instead of a ListResponse whose
// meta.offset silently contradicts their request.
//
// An empty value (`?offset=`) is treated as absent: `c.QueryParam`
// returns "" for both shapes and clients that accidentally emit a
// trailing `?offset=` (common output of a templated URL with an empty
// variable) get the same semantics as omitting the param entirely.
func rejectOffsetParam(c *echo.Context) error {
	return rejectPaginationKey(c, "offset")
}

// rejectLimitParam returns a ValidationError if the caller supplied a
// `limit` query parameter. List endpoints that return the full result
// set and hard-code Meta.Limit=len(data) must call this so clients
// sending ?limit=N receive an explicit error instead of a response
// whose meta.limit silently does not match the request.
//
// An empty value (`?limit=`) is treated as absent, matching the
// behavior of rejectOffsetParam.
func rejectLimitParam(c *echo.Context) error {
	return rejectPaginationKey(c, "limit")
}

// rejectPaginationParams composes rejectOffsetParam and rejectLimitParam
// for endpoints that do not support any pagination query parameters.
// First non-nil error wins so the caller sees one violation at a time.
//
// An empty value (`?offset=` / `?limit=`) is treated as absent, inherited
// from rejectOffsetParam / rejectLimitParam.
func rejectPaginationParams(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return err
	}
	return rejectLimitParam(c)
}

// rejectPaginationKey is the shared implementation of
// rejectOffsetParam / rejectLimitParam. The offset case treats "0" as
// absent so a caller sending the documented default is not gratuitously
// rejected; any other present value (including malformed or negative) is
// surfaced as a structured ValidationError. The limit case rejects any
// present value — there is no "default" for limit on unpaginated
// endpoints because the endpoint advertises Limit=len(data).
func rejectPaginationKey(c *echo.Context, key string) error {
	raw := c.QueryParam(key)
	if raw == "" {
		return nil
	}
	if key == "offset" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed == 0 {
			return nil
		}
	}
	detail := "endpoint does not paginate — drop the limit param (limit is not supported)"
	if key == "offset" {
		detail = "endpoint does not paginate — drop the offset param or use 0"
	}
	return &services.ValidationError{
		Field: apiValidationField(key),
		// `raw` is caller-supplied query input; echoing it names the
		// rejected value for the client without leaking server internals.
		Message: clientSafeMessage(fmt.Sprintf("not supported on this endpoint (got %q)", raw)),
		Detail:  detail,
	}
}

func apiValidationField(field string) string {
	if !apiValidationFieldNameIsClientFacing(field) {
		panic("invalid ValidationError.Field: " + field)
	}
	return field
}

func apiValidationFieldNameIsClientFacing(fieldName string) bool {
	if fieldName == "" {
		return false
	}
	if _, ok := apiValidationSnakeQueryFields[fieldName]; ok {
		return true
	}
	if strings.Contains(fieldName, "_") {
		return false
	}
	for _, segment := range strings.Split(fieldName, ".") {
		if segment == "" {
			return false
		}
		for i, r := range segment {
			switch {
			case i == 0 && r >= 'a' && r <= 'z':
				continue
			case i > 0 && r >= 'a' && r <= 'z':
				continue
			case i > 0 && r >= 'A' && r <= 'Z':
				continue
			case i > 0 && r >= '0' && r <= '9':
				continue
			default:
				return false
			}
		}
	}
	return true
}

var apiValidationSnakeQueryFields = map[string]struct{}{
	"config_id": {},
}

// unpagedListMetadata is the canonical constructor for ListResponse
// metadata on endpoints that return the full result set. Callers MUST
// invoke rejectPaginationParams (or rejectOffsetParam + rejectLimitParam)
// at handler entry — enforced by the pagination contract test.
//
// A negative count is clamped to 0 so the ListMetadata invariant
// (len(Data) <= Meta.Limit when Meta.Limit > 0) can never be violated
// via a miscounted caller; the only legitimate way to reach this helper
// with a negative number is a bug upstream, and surfacing {Limit: -1}
// would silently propagate the bug to clients.
func unpagedListMetadata(count int) ListMetadata {
	if count < 0 {
		count = 0
	}
	return ListMetadata{Total: count, Limit: count, Offset: 0}
}

// clampSlice enforces the ListMetadata invariant `len(Data) <= Limit` on
// any slice a handler is about to return when Limit > 0. A non-positive
// limit is treated as "unbounded" (matches parsePagination's behavior:
// invalid / missing limits fall through to DefaultLimit; only a caller
// deliberately bypassing parsePagination can reach here with Limit<=0).
// Returning the input slice unchanged when it already fits avoids an
// unnecessary copy on the hot path. Tested in isolation (see
// response_test.go::TestClampSlice) so the defence-in-depth handler
// layer is proven regardless of what its service returns.
func clampSlice[T any](items []T, limit int) []T {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	return items[:limit]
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
