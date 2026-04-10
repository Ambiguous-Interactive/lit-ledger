-- Device registrations for mobile push notifications via AWS SNS.
CREATE TABLE device_registrations (
    id INTEGER PRIMARY KEY,
    device_token TEXT NOT NULL,
    platform TEXT NOT NULL CHECK(platform IN ('android', 'ios')),
    device_name TEXT,
    sns_endpoint_arn TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX idx_device_registrations_token ON device_registrations(device_token);
CREATE INDEX idx_device_registrations_platform ON device_registrations(platform);
