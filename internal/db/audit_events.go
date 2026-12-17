package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const insertAuditEventReturningIDSQL = `
	INSERT INTO audit_events (
		occurred_at, event_type, outcome, actor_user_id, actor_session_id,
		target_user_id, library_id, target_type, target_id, ip_address,
		user_agent, metadata_json
	)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	RETURNING id`

// AuditEventRepository provides append-only audit log operations.
type AuditEventRepository struct {
	db *DB
}

// AuditEventListFilter filters audit event list reads.
type AuditEventListFilter struct {
	EventType    string
	ActorUserID  int64
	TargetUserID int64
	LibraryID    int64
	Limit        int
	Offset       int
}

type auditEventQueryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewAuditEventRepository returns an AuditEventRepository backed by the given DB.
func NewAuditEventRepository(db *DB) *AuditEventRepository {
	return &AuditEventRepository{db: db}
}

// Record appends an audit event and returns its generated ID.
func (r *AuditEventRepository) Record(ctx context.Context, event *models.AuditEvent) (int64, error) {
	return r.record(ctx, r.db.Writer(), event)
}

// RecordTx appends an audit event using tx, rolling back with the caller's
// transaction if the append fails.
func (r *AuditEventRepository) RecordTx(ctx context.Context, tx *sql.Tx, event *models.AuditEvent) (int64, error) {
	if tx == nil {
		return 0, fmt.Errorf("audit event repository: tx is nil")
	}
	return r.record(ctx, tx, event)
}

func (r *AuditEventRepository) record(ctx context.Context, queryer auditEventQueryRower, event *models.AuditEvent) (int64, error) {
	if event == nil {
		return 0, fmt.Errorf("audit event is nil")
	}
	if err := validateAuditEvent(event); err != nil {
		return 0, err
	}
	if event.OccurredAt.Time.IsZero() {
		event.OccurredAt = models.Now()
	}
	metadataJSON, err := marshalAuditMetadata(event.Metadata)
	if err != nil {
		return 0, err
	}

	query := r.db.Dialect().RewritePlaceholders(insertAuditEventReturningIDSQL)
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; audit fields are still bound as parameters
	if err := queryer.QueryRowContext(ctx,
		query,
		event.OccurredAt,
		strings.TrimSpace(event.EventType),
		strings.TrimSpace(event.Outcome),
		nullInt64Ptr(event.ActorUserID),
		nullInt64Ptr(event.ActorSessionID),
		nullInt64Ptr(event.TargetUserID),
		nullInt64Ptr(event.LibraryID),
		strings.TrimSpace(event.TargetType),
		strings.TrimSpace(event.TargetID),
		nullString(strings.TrimSpace(event.IPAddress)),
		nullString(models.NormalizeAuditUserAgent(event.UserAgent)),
		metadataJSON,
	).Scan(&id); err != nil {
		return 0, fmt.Errorf("recording audit event: %w", err)
	}
	event.ID = id
	event.EventType = strings.TrimSpace(event.EventType)
	event.Outcome = strings.TrimSpace(event.Outcome)
	event.TargetType = strings.TrimSpace(event.TargetType)
	event.TargetID = strings.TrimSpace(event.TargetID)
	event.IPAddress = strings.TrimSpace(event.IPAddress)
	event.UserAgent = models.NormalizeAuditUserAgent(event.UserAgent)
	return id, nil
}

// GetByID returns one audit event by ID.
func (r *AuditEventRepository) GetByID(ctx context.Context, id int64) (*models.AuditEvent, error) {
	if id <= 0 {
		return nil, fmt.Errorf("audit event repository: id must be positive")
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, occurred_at, event_type, outcome, actor_user_id,
			actor_session_id, target_user_id, library_id, target_type,
			target_id, ip_address, user_agent, metadata_json
		FROM audit_events
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	return scanAuditEvent(r.db.Reader().QueryRowContext(ctx, query, id))
}

// List returns audit events ordered newest first.
func (r *AuditEventRepository) List(ctx context.Context, filter AuditEventListFilter) ([]models.AuditEvent, int, error) {
	if err := validateAuditEventListFilter(filter); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePagination(filter.Limit, filter.Offset)
	where, args := auditEventWhere(filter)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM audit_events" + where)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; filters are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting audit events: %w", err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, occurred_at, event_type, outcome, actor_user_id,
			actor_session_id, target_user_id, library_id, target_type,
			target_id, ip_address, user_agent, metadata_json
		FROM audit_events` + where + `
		ORDER BY occurred_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	queryArgs := append(append([]any{}, args...), limit, offset)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; filters and pagination are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing audit events: %w", err)
	}
	defer rows.Close()

	events, err := scanAuditEventRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return events, total, nil
}

func validateAuditEvent(event *models.AuditEvent) error {
	if strings.TrimSpace(event.EventType) == "" {
		return fmt.Errorf("audit event repository: event_type is required")
	}
	if !models.IsAuditOutcome(strings.TrimSpace(event.Outcome)) {
		return fmt.Errorf("audit event repository: invalid outcome %q", event.Outcome)
	}
	if event.ActorUserID != nil {
		if err := requirePositiveUserID("audit event repository actor", *event.ActorUserID); err != nil {
			return err
		}
	}
	if event.ActorSessionID != nil && *event.ActorSessionID <= 0 {
		return fmt.Errorf("audit event repository: actor_session_id must be positive")
	}
	if event.TargetUserID != nil {
		if err := requirePositiveUserID("audit event repository target", *event.TargetUserID); err != nil {
			return err
		}
	}
	if event.LibraryID != nil {
		if err := requirePositiveLibraryID("audit event repository", *event.LibraryID); err != nil {
			return err
		}
	}
	if strings.TrimSpace(event.TargetType) == "" {
		return fmt.Errorf("audit event repository: target_type is required")
	}
	if strings.TrimSpace(event.TargetID) == "" {
		return fmt.Errorf("audit event repository: target_id is required")
	}
	return nil
}

func validateAuditEventListFilter(filter AuditEventListFilter) error {
	if filter.ActorUserID < 0 {
		return fmt.Errorf("audit event repository: actor_user_id must be positive")
	}
	if filter.TargetUserID < 0 {
		return fmt.Errorf("audit event repository: target_user_id must be positive")
	}
	if filter.LibraryID < 0 {
		return fmt.Errorf("audit event repository: library_id must be positive")
	}
	return nil
}

func auditEventWhere(filter AuditEventListFilter) (string, []any) {
	var conditions []string
	var args []any
	if eventType := strings.TrimSpace(filter.EventType); eventType != "" {
		conditions = append(conditions, "event_type = ?")
		args = append(args, eventType)
	}
	if filter.ActorUserID > 0 {
		conditions = append(conditions, "actor_user_id = ?")
		args = append(args, filter.ActorUserID)
	}
	if filter.TargetUserID > 0 {
		conditions = append(conditions, "target_user_id = ?")
		args = append(args, filter.TargetUserID)
	}
	if filter.LibraryID > 0 {
		conditions = append(conditions, "library_id = ?")
		args = append(args, filter.LibraryID)
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func marshalAuditMetadata(metadata map[string]string) (string, error) {
	if len(metadata) == 0 {
		return "{}", nil
	}
	copyMap := make(map[string]string, len(metadata))
	for key, value := range metadata {
		key = strings.TrimSpace(key)
		if key == "" {
			return "", fmt.Errorf("audit event repository: metadata keys must not be empty")
		}
		copyMap[key] = value
	}
	raw, err := json.Marshal(copyMap)
	if err != nil {
		return "", fmt.Errorf("marshal audit metadata: %w", err)
	}
	return string(raw), nil
}

func scanAuditEvent(row interface {
	Scan(dest ...any) error
}) (*models.AuditEvent, error) {
	event, err := scanAuditEventRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning audit event: %w", err)
	}
	return event, nil
}

func scanAuditEventRows(rows *sql.Rows) ([]models.AuditEvent, error) {
	var events []models.AuditEvent
	for rows.Next() {
		event, err := scanAuditEventRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning audit event row: %w", err)
		}
		events = append(events, *event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating audit event rows: %w", err)
	}
	return events, nil
}

func scanAuditEventRow(row interface {
	Scan(dest ...any) error
}) (*models.AuditEvent, error) {
	var (
		event                                     models.AuditEvent
		actorUserID, actorSessionID, targetUserID sql.NullInt64
		libraryID                                 sql.NullInt64
		ipAddress, userAgent, metadataJSON        sql.NullString
	)
	if err := row.Scan(
		&event.ID,
		&event.OccurredAt,
		&event.EventType,
		&event.Outcome,
		&actorUserID,
		&actorSessionID,
		&targetUserID,
		&libraryID,
		&event.TargetType,
		&event.TargetID,
		&ipAddress,
		&userAgent,
		&metadataJSON,
	); err != nil {
		return nil, err
	}
	event.ActorUserID = toInt64Ptr(actorUserID)
	event.ActorSessionID = toInt64Ptr(actorSessionID)
	event.TargetUserID = toInt64Ptr(targetUserID)
	event.LibraryID = toInt64Ptr(libraryID)
	event.IPAddress = ipAddress.String
	event.UserAgent = models.NormalizeAuditUserAgent(userAgent.String)
	event.Metadata = map[string]string{}
	rawMetadata := strings.TrimSpace(metadataJSON.String)
	if rawMetadata == "" {
		rawMetadata = "{}"
	}
	if err := json.Unmarshal([]byte(rawMetadata), &event.Metadata); err != nil {
		return nil, fmt.Errorf("unmarshal audit metadata for event "+strconv.FormatInt(event.ID, 10)+": %w", err)
	}
	if event.Metadata == nil {
		event.Metadata = map[string]string{}
	}
	return &event, nil
}
