-- 009_user_reviews_ratings.sql
-- User reviews, ratings, reading status, personal recommendations, and recommendation cache.

CREATE TABLE user_ratings (
    id         INTEGER PRIMARY KEY,
    book_id    INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    rating     INTEGER NOT NULL CHECK(rating >= 1 AND rating <= 5),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(book_id)
) STRICT;

CREATE INDEX idx_user_ratings_book_id ON user_ratings(book_id);
CREATE INDEX idx_user_ratings_rating ON user_ratings(rating);

CREATE TABLE user_reviews (
    id                INTEGER PRIMARY KEY,
    book_id           INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    review_text       TEXT    NOT NULL,
    contains_spoilers INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    UNIQUE(book_id)
) STRICT;

CREATE INDEX idx_user_reviews_book_id ON user_reviews(book_id);

CREATE TABLE reading_status (
    id          INTEGER PRIMARY KEY,
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    status      TEXT    NOT NULL CHECK(status IN ('want_to_read', 'reading', 'read', 'abandoned')),
    started_at  INTEGER,
    finished_at INTEGER,
    updated_at  INTEGER NOT NULL,
    UNIQUE(book_id)
) STRICT;

CREATE INDEX idx_reading_status_book_id ON reading_status(book_id);
CREATE INDEX idx_reading_status_status ON reading_status(status);

CREATE TABLE personal_recommendations (
    id         INTEGER PRIMARY KEY,
    book_id    INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    contact_id INTEGER NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    note       TEXT,
    created_at INTEGER NOT NULL,
    UNIQUE(book_id, contact_id)
) STRICT;

CREATE INDEX idx_personal_recommendations_book_id ON personal_recommendations(book_id);
CREATE INDEX idx_personal_recommendations_contact_id ON personal_recommendations(contact_id);

CREATE TABLE recommendation_cache (
    id                INTEGER PRIMARY KEY,
    book_id           INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    recommended_title TEXT    NOT NULL,
    recommended_author TEXT,
    source            TEXT    NOT NULL,
    score             REAL    NOT NULL DEFAULT 0.0,
    reason            TEXT,
    fetched_at        INTEGER NOT NULL,
    UNIQUE(book_id, recommended_title, source)
) STRICT;

CREATE INDEX idx_recommendation_cache_book_id_source ON recommendation_cache(book_id, source);
CREATE INDEX idx_recommendation_cache_source ON recommendation_cache(source);
