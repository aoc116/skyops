BEGIN;

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS secondary_password_hash TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS secondary_password_updated_at TIMESTAMPTZ NULL;

COMMIT;
