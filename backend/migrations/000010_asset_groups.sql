BEGIN;

CREATE TABLE IF NOT EXISTS asset_groups (
    id BIGSERIAL PRIMARY KEY,

    name VARCHAR(100) NOT NULL UNIQUE,

    description TEXT NOT NULL DEFAULT '',

    color VARCHAR(32) NOT NULL DEFAULT '#3478f6',

    sort_order INT NOT NULL DEFAULT 0,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_asset_groups_name
        CHECK (length(trim(name)) > 0),

    CONSTRAINT chk_asset_groups_color
        CHECK (
            color ~ '^#[0-9a-fA-F]{6}$'
            OR color ~ '^#[0-9a-fA-F]{3}$'
        )
);

ALTER TABLE assets
    ADD COLUMN IF NOT EXISTS group_id BIGINT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'fk_assets_asset_group'
    ) THEN
        ALTER TABLE assets
            ADD CONSTRAINT fk_assets_asset_group
            FOREIGN KEY (group_id)
            REFERENCES asset_groups(id)
            ON DELETE SET NULL;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_assets_group_id
    ON assets(group_id);

CREATE INDEX IF NOT EXISTS idx_asset_groups_sort
    ON asset_groups(sort_order ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_asset_groups_updated
    ON asset_groups(updated_at DESC);

COMMIT;
