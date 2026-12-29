BEGIN;

ALTER TABLE assets
    ADD COLUMN IF NOT EXISTS last_metrics JSONB;

ALTER TABLE assets
    ADD COLUMN IF NOT EXISTS last_metrics_at TIMESTAMPTZ;

COMMENT ON COLUMN assets.last_metrics IS
    '最近一次 Linux SSH 深度探测系统指标，仅 Linux 资产使用';

COMMENT ON COLUMN assets.last_metrics_at IS
    '最近一次 Linux 系统指标采集时间';

CREATE INDEX IF NOT EXISTS idx_assets_last_metrics_at
    ON assets(last_metrics_at DESC)
    WHERE last_metrics_at IS NOT NULL;

COMMIT;
