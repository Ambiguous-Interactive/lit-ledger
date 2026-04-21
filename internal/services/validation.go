package services

// ValidationError represents a field-level validation failure.
//
// Message is the client-safe human-readable reason. Detail is an optional
// operator-facing diagnostic payload (e.g. the raw attempted value, the
// underlying filesystem error) that is INTENTIONALLY omitted from Error()
// and must not be serialized into HTTP responses; it is surfaced only to
// server-side logs by the API error handler.
//
// The `json:"-"` tag on Detail is defense-in-depth on top of Error() not
// embedding Detail: even if a future handler accidentally serializes the
// struct directly via c.JSON(…, valErr) instead of routing through
// handleError, the JSON encoder will still drop Detail from the wire.
type ValidationError struct {
	Field   string
	Message string
	Detail  string `json:"-"`
}

// Error implements the error interface. It intentionally omits Detail so
// callers that accidentally propagate the error text to clients do not
// leak operator-only diagnostics.
func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Message
}
