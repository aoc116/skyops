ALTER TABLE hardening_policies
    ADD COLUMN IF NOT EXISTS is_default BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE hardening_jobs
    ADD COLUMN IF NOT EXISTS confirm_token_hash VARCHAR(128),
    ADD COLUMN IF NOT EXISTS confirm_token_expires_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS confirm_token_used_at TIMESTAMPTZ;

ALTER TABLE hardening_jobs DROP CONSTRAINT IF EXISTS batch15_confirm_token_shape;
ALTER TABLE hardening_jobs ADD CONSTRAINT batch15_confirm_token_shape CHECK (
    (confirm_token_hash IS NULL AND confirm_token_expires_at IS NULL AND confirm_token_used_at IS NULL)
    OR (
        confirm_token_hash IS NOT NULL
        AND confirm_token_hash ~ '^[0-9a-f]{64}$'
        AND confirm_token_expires_at IS NOT NULL
        AND (confirm_token_used_at IS NULL OR confirm_token_used_at < confirm_token_expires_at)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_hardening_jobs_confirm_token_hash
    ON hardening_jobs(confirm_token_hash) WHERE confirm_token_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_hardening_jobs_confirm_token_expiry
    ON hardening_jobs(confirm_token_expires_at)
    WHERE confirm_token_hash IS NOT NULL AND confirm_token_used_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_hardening_jobs_latest_asset
    ON hardening_jobs(asset_id, created_at DESC, id DESC);

-- Keep the scope key in the database, so the unique index and the atomic
-- set-default operation always use exactly the same identity. Batch 10 was
-- shipped before asset_groups; support its string-based group identities as
-- well as installs that have migrated policies to group_id.
DO $batch15_scope$
DECLARE
    scope_col text;
    group_cols text;
    scope_expr text;
    group_expr text;
    has_groups boolean;
    expr text;
BEGIN
    SELECT column_name INTO scope_col
    FROM information_schema.columns
    WHERE table_schema=current_schema() AND table_name='hardening_policies'
      AND column_name IN ('scope','scope_type')
    ORDER BY CASE column_name WHEN 'scope' THEN 0 ELSE 1 END LIMIT 1;
    IF scope_col IS NULL THEN
        RAISE EXCEPTION 'Batch 15 requires hardening_policies.scope or scope_type';
    END IF;
    SELECT string_agg(CASE WHEN column_name IN ('group_id','scope_id')
        THEN format('NULLIF(NULLIF(btrim(%I::text), ''''), ''0'')',column_name)
        ELSE format('NULLIF(btrim(%I::text), '''')',column_name) END, ', ' ORDER BY
        CASE column_name WHEN 'group_id' THEN 0 WHEN 'scope_id' THEN 1
        WHEN 'group_name' THEN 2 WHEN 'group_key' THEN 3 WHEN 'scope_key' THEN 4
        WHEN 'scope_value' THEN 5 WHEN 'group' THEN 6 ELSE 7 END)
    INTO group_cols
    FROM information_schema.columns
    WHERE table_schema=current_schema() AND table_name='hardening_policies'
      AND column_name IN ('group_id','scope_id','group_name','group_key','scope_key','scope_value','group');
    scope_expr := format('lower(btrim(%I::text))',scope_col);
    IF group_cols IS NULL THEN
        EXECUTE format('SELECT EXISTS(SELECT 1 FROM hardening_policies WHERE %s IN (''group'',''asset_group''))',scope_expr)
            INTO has_groups;
        IF has_groups THEN
            RAISE EXCEPTION 'Group policy identity column not recognized; reconcile scope mapping before migration';
        END IF;
        group_expr := 'NULL::text';
    ELSE
        group_expr := 'COALESCE(' || group_cols || ', NULL::text)';
    END IF;
    expr := format(
        'CASE WHEN %s IN (''global'',''all'') THEN ''global''
          WHEN %s IN (''group'',''asset_group'') THEN ''group:'' || %s
          WHEN %s LIKE ''group:%%'' THEN ''group:'' || btrim(substring(btrim(%I::text) from 7))
          ELSE NULL END',
        scope_expr,scope_expr,group_expr,scope_expr,scope_col);
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
        WHERE table_schema=current_schema() AND table_name='hardening_policies'
          AND column_name='batch15_scope_key') THEN
        EXECUTE format('ALTER TABLE hardening_policies ADD COLUMN batch15_scope_key TEXT GENERATED ALWAYS AS (%s) STORED',expr);
    END IF;
END
$batch15_scope$;

ALTER TABLE hardening_policies DROP CONSTRAINT IF EXISTS batch15_policy_scope_valid;
ALTER TABLE hardening_policies ADD CONSTRAINT batch15_policy_scope_valid CHECK (
    batch15_scope_key IS NOT NULL AND batch15_scope_key <> 'group:'
);
-- Do not silently select a different policy if historical defaults conflict.
-- Such a database fails migration and requires explicit operator reconciliation.
CREATE UNIQUE INDEX IF NOT EXISTS idx_hardening_policies_one_default_per_scope
    ON hardening_policies(batch15_scope_key) WHERE is_default = TRUE;

-- Unknown Windows modes fail closed. Verify the allowlist against the actual
-- Batch 10 automatic mode constants before production deployment.
CREATE OR REPLACE FUNCTION batch15_windows_manual(os_name text, execution_mode text)
RETURNS boolean LANGUAGE sql IMMUTABLE SET search_path=pg_catalog AS $$
    SELECT lower(btrim(coalesce(os_name,'')))='windows'
       AND lower(btrim(coalesce(execution_mode,''))) NOT IN
       ('ssh','openssh','auto','automatic','execute','windows_ssh','windows_openssh',
        'windows_auto','auto_ssh','ssh_auto','windows_ssh_auto','rdp_ssh')
$$;

-- A legacy device_confirmed=true code path cannot commit a manual confirmation
-- without the consumed receipt. Previously confirmed historical jobs are not
-- retroactively invalidated.
CREATE OR REPLACE FUNCTION batch15_guard_manual_receipt()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    manual_job boolean;
    previous_status text;
BEGIN
    manual_job := batch15_windows_manual(NEW.os_type::text, NEW.mode::text);
    IF TG_OP='UPDATE' THEN
        previous_status := OLD.status::text;
        IF OLD.confirm_token_hash IS NOT NULL AND
           (NEW.confirm_token_hash IS DISTINCT FROM OLD.confirm_token_hash
            OR NEW.confirm_token_expires_at IS DISTINCT FROM OLD.confirm_token_expires_at
            OR NEW.asset_id IS DISTINCT FROM OLD.asset_id
            OR NEW.os_type IS DISTINCT FROM OLD.os_type
            OR NEW.mode IS DISTINCT FROM OLD.mode
            OR NEW.target_port IS DISTINCT FROM OLD.target_port) THEN
            RAISE EXCEPTION 'Issued manual confirmation receipt is immutable';
        END IF;
        IF OLD.confirm_token_used_at IS NOT NULL
            AND NEW.confirm_token_used_at IS DISTINCT FROM OLD.confirm_token_used_at THEN
            RAISE EXCEPTION 'Consumed confirmation receipt cannot be reset';
        END IF;
    END IF;
    IF NEW.confirm_token_hash IS NOT NULL AND NOT manual_job THEN
        RAISE EXCEPTION 'Confirmation receipt is only for Windows manual jobs';
    END IF;
    IF manual_job AND NEW.status::text='confirmed'
       AND (TG_OP='INSERT' OR previous_status IS DISTINCT FROM 'confirmed')
       AND NEW.confirm_token_used_at IS NULL THEN
        RAISE EXCEPTION 'Windows manual confirmation requires a consumed receipt';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS batch15_guard_manual_receipt ON hardening_jobs;
CREATE TRIGGER batch15_guard_manual_receipt
    BEFORE INSERT OR UPDATE ON hardening_jobs
    FOR EACH ROW EXECUTE FUNCTION batch15_guard_manual_receipt();

-- Consuming the token without finalizing the job in the same transaction is
-- invalid. This also keeps a receipt reusable if the final writeback rolls back.
CREATE OR REPLACE FUNCTION batch15_require_receipt_finalized()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE confirmed boolean;
BEGIN
    IF NEW.confirm_token_used_at IS NOT NULL AND OLD.confirm_token_used_at IS NULL THEN
        SELECT status::text='confirmed' INTO confirmed
        FROM hardening_jobs WHERE id=NEW.id;
        IF confirmed IS DISTINCT FROM TRUE THEN
            RAISE EXCEPTION 'Receipt consumption and job confirmation must commit together';
        END IF;
    END IF;
    RETURN NULL;
END;
$$;

DROP TRIGGER IF EXISTS batch15_require_receipt_finalized ON hardening_jobs;
CREATE CONSTRAINT TRIGGER batch15_require_receipt_finalized
    AFTER UPDATE ON hardening_jobs DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION batch15_require_receipt_finalized();

-- Canonical host lookup for batch import, not a new global endpoint uniqueness
-- policy. Existing logical assets may intentionally share a host/port.
CREATE OR REPLACE FUNCTION batch15_normalize_host(input text)
RETURNS text LANGUAGE plpgsql IMMUTABLE STRICT SET search_path=pg_catalog AS $$
DECLARE v text := btrim(input);
BEGIN
    IF left(v,1)='[' AND right(v,1)=']' THEN
        v := substring(v from 2 for length(v)-2);
    END IF;
    IF position(':' in v)>0 OR v ~ '^[0-9]+(\.[0-9]+){3}$' THEN
        BEGIN
            RETURN host(v::inet);
        EXCEPTION WHEN invalid_text_representation THEN
            RETURN lower(rtrim(v,'.'));
        END;
    END IF;
    RETURN lower(rtrim(v,'.'));
END;
$$;

CREATE INDEX IF NOT EXISTS idx_assets_batch15_host_port
    ON assets(batch15_normalize_host(host),port)
    WHERE deleted_at IS NULL;
