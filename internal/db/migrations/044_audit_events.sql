-- Append-only administrative/security audit log.
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent append-only audit schema lives in
-- internal/db/migrations/postgres/048_audit_events.sql.
CREATE TABLE audit_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    occurred_at INTEGER NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type <> ''),
    outcome TEXT NOT NULL CHECK (outcome IN ('success', 'failure')),
    actor_user_id INTEGER,
    actor_session_id INTEGER,
    target_user_id INTEGER,
    library_id INTEGER,
    target_type TEXT NOT NULL CHECK (target_type <> ''),
    target_id TEXT NOT NULL CHECK (target_id <> ''),
    ip_address TEXT,
    user_agent TEXT,
    metadata_json TEXT NOT NULL DEFAULT '{}',
    CHECK (json_valid(metadata_json))
) STRICT;

CREATE INDEX idx_audit_events_occurred_id ON audit_events(occurred_at DESC, id DESC);
CREATE INDEX idx_audit_events_event_type ON audit_events(event_type);
CREATE INDEX idx_audit_events_actor_user_id ON audit_events(actor_user_id);
CREATE INDEX idx_audit_events_target_user_id ON audit_events(target_user_id);
CREATE INDEX idx_audit_events_library_id ON audit_events(library_id);
CREATE INDEX idx_audit_events_target ON audit_events(target_type, target_id);

CREATE TRIGGER audit_events_no_update
BEFORE UPDATE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events is append-only');
END;

CREATE TRIGGER audit_events_no_delete
BEFORE DELETE ON audit_events
BEGIN
    SELECT RAISE(ABORT, 'audit_events is append-only');
END;
