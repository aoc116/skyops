CREATE TABLE IF NOT EXISTS monitor_settings (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    asset_probe_interval_sec INTEGER NOT NULL DEFAULT 120
        CHECK (asset_probe_interval_sec BETWEEN 15 AND 86400),
    relay_probe_interval_sec INTEGER NOT NULL DEFAULT 60
        CHECK (relay_probe_interval_sec BETWEEN 15 AND 86400),
    max_concurrency INTEGER NOT NULL DEFAULT 8
        CHECK (max_concurrency BETWEEN 1 AND 32),
    cpu_alert_threshold DOUBLE PRECISION NOT NULL DEFAULT 85
        CHECK (cpu_alert_threshold >= 0.01 AND cpu_alert_threshold <= 100),
    mem_alert_threshold DOUBLE PRECISION NOT NULL DEFAULT 85
        CHECK (mem_alert_threshold >= 0.01 AND mem_alert_threshold <= 100),
    disk_alert_threshold DOUBLE PRECISION NOT NULL DEFAULT 85
        CHECK (disk_alert_threshold >= 0.01 AND disk_alert_threshold <= 100),
    load_alert_multiplier DOUBLE PRECISION NOT NULL DEFAULT 1.5
        CHECK (load_alert_multiplier >= 0.1 AND load_alert_multiplier <= 64),
    relay_latency_alert_ms INTEGER NOT NULL DEFAULT 300
        CHECK (relay_latency_alert_ms BETWEEN 1 AND 60000),
    last_asset_sweep_at TIMESTAMPTZ,
    last_relay_sweep_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO monitor_settings (id) VALUES (1)
ON CONFLICT (id) DO NOTHING;

-- Keep only the last monitoring outcome per target. Existing assets and
-- relay_nodes remain the canonical inventory; their manual probes are preserved.
CREATE TABLE IF NOT EXISTS monitor_asset_results (
    asset_id BIGINT PRIMARY KEY REFERENCES assets(id) ON DELETE CASCADE,
    state VARCHAR(16) NOT NULL CHECK (state IN ('online', 'offline', 'unknown')),
    latency_ms BIGINT CHECK (latency_ms >= 0),
    checked_at TIMESTAMPTZ NOT NULL,
    probe_error BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE TABLE IF NOT EXISTS monitor_relay_results (
    relay_node_id BIGINT PRIMARY KEY REFERENCES relay_nodes(id) ON DELETE CASCADE,
    state VARCHAR(16) NOT NULL CHECK (state IN ('online', 'offline', 'unknown')),
    latency_ms BIGINT CHECK (latency_ms >= 0),
    checked_at TIMESTAMPTZ NOT NULL,
    probe_error BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX IF NOT EXISTS idx_monitor_asset_results_checked_at
    ON monitor_asset_results (checked_at);
CREATE INDEX IF NOT EXISTS idx_monitor_relay_results_checked_at
    ON monitor_relay_results (checked_at);
