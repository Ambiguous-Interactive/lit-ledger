-- 005_llm_embeddings.sql
-- Tables for LLM embeddings and recommendations.

CREATE TABLE book_embeddings (
    id         INTEGER PRIMARY KEY,
    book_id    INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    model      TEXT    NOT NULL,
    embedding  BLOB    NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(book_id, model)
) STRICT;

CREATE INDEX idx_book_embeddings_book_id ON book_embeddings(book_id);

CREATE TABLE recommendations (
    id           INTEGER PRIMARY KEY,
    book_id      INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    title        TEXT    NOT NULL,
    author       TEXT,
    reason       TEXT,
    confidence   REAL    NOT NULL DEFAULT 0.0,
    source       TEXT    NOT NULL DEFAULT 'llm',
    generated_at INTEGER NOT NULL,
    dismissed    INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX idx_recommendations_book_id ON recommendations(book_id);
CREATE INDEX idx_recommendations_dismissed ON recommendations(dismissed);
