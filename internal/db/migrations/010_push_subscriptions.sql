CREATE TABLE push_subscriptions (
    id          INTEGER PRIMARY KEY,
    endpoint    TEXT    NOT NULL UNIQUE,
    key_p256dh  TEXT    NOT NULL,
    key_auth    TEXT    NOT NULL,
    user_agent  TEXT,
    created_at  INTEGER NOT NULL
) STRICT;
