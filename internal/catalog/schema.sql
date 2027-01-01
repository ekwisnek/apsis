CREATE TABLE IF NOT EXISTS imports (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source text NOT NULL,
    filename text NOT NULL,
    sha256 text NOT NULL,
    imported_at timestamptz NOT NULL DEFAULT now(),
    record_count integer NOT NULL DEFAULT 0,
    UNIQUE(source, sha256)
);
ALTER TABLE imports ADD COLUMN IF NOT EXISTS historical boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS objects (
    norad_id bigint PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS elements (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    norad_id bigint NOT NULL REFERENCES objects(norad_id),
    epoch timestamptz NOT NULL,
    payload jsonb NOT NULL,
    sha256 text NOT NULL,
    UNIQUE(norad_id, sha256)
);
ALTER TABLE elements ADD COLUMN IF NOT EXISTS historical_only boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS elements_latest ON elements(norad_id, epoch DESC, id DESC);
CREATE TABLE IF NOT EXISTS import_elements (
    import_id bigint NOT NULL REFERENCES imports(id),
    element_id bigint NOT NULL REFERENCES elements(id),
    PRIMARY KEY(import_id, element_id)
);
CREATE TABLE IF NOT EXISTS enrichment_imports (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('satcat','gcat')),
    source text NOT NULL,
    filename text NOT NULL,
    sha256 text NOT NULL,
    observed_at timestamptz NOT NULL,
    imported_at timestamptz NOT NULL DEFAULT now(),
    record_count integer NOT NULL DEFAULT 0,
    UNIQUE(kind, source, sha256)
);
CREATE INDEX IF NOT EXISTS import_element_history ON import_elements(element_id,import_id);
CREATE TABLE IF NOT EXISTS enrichment_rows (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    import_id bigint NOT NULL REFERENCES enrichment_imports(id),
    row_number integer NOT NULL,
    record_key text NOT NULL,
    norad_id bigint,
    designator text NOT NULL,
    fields jsonb NOT NULL,
    payload jsonb NOT NULL,
    caution text NOT NULL,
    UNIQUE(import_id, row_number)
);
CREATE INDEX IF NOT EXISTS enrichment_lookup ON enrichment_rows(import_id, record_key);
CREATE TABLE IF NOT EXISTS pull_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider text NOT NULL,
    source_url text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    http_status integer,
    etag text NOT NULL DEFAULT '',
    last_modified text NOT NULL DEFAULT '',
    sha256 text NOT NULL DEFAULT '',
    import_id bigint REFERENCES enrichment_imports(id),
    outcome text NOT NULL DEFAULT 'running',
    error text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS pull_provider_history ON pull_runs(provider,id DESC);
ALTER TABLE enrichment_imports DROP CONSTRAINT IF EXISTS enrichment_imports_kind_check;
ALTER TABLE enrichment_imports ADD CONSTRAINT enrichment_imports_kind_check CHECK (kind IN ('satcat','gcat','satcat-owners','satcat-sites','gcat-orgs','socrates','noaa-kp','noaa-f107','cdm','ll2','supgp','gfz-kp','noaa-alerts','satnogs-satellites','satnogs-transmitters','discos','space-track-tip','iss-oem'));
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS omm_import_id bigint REFERENCES imports(id);
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS retry_after timestamptz;
CREATE INDEX IF NOT EXISTS pull_import_history ON pull_runs(import_id,id DESC);
CREATE TABLE IF NOT EXISTS dictionary_rows (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    import_id bigint NOT NULL REFERENCES enrichment_imports(id),
    namespace text NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    payload jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS dictionary_code ON dictionary_rows(namespace,code,import_id);
CREATE TABLE IF NOT EXISTS identity_decisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    observation_id bigint NOT NULL REFERENCES enrichment_rows(id),
    object_id bigint NOT NULL REFERENCES objects(norad_id),
    action text NOT NULL CHECK (action IN ('approve','reject')),
    reviewer text NOT NULL,
    reason text NOT NULL,
    decided_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS identity_decision_latest ON identity_decisions(observation_id,id DESC);
CREATE TABLE IF NOT EXISTS schedule_state (
    provider text PRIMARY KEY,
    interval_seconds bigint NOT NULL,
    next_run timestamptz NOT NULL,
    last_started timestamptz,
    last_finished timestamptz,
    halted boolean NOT NULL DEFAULT false,
    failures integer NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT ''
);

ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS snapshot_manifest text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS analysis_rows (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 import_id bigint NOT NULL REFERENCES enrichment_imports(id),
 row_number integer NOT NULL,
 data jsonb NOT NULL,
 UNIQUE(import_id,row_number)
);
CREATE INDEX IF NOT EXISTS analysis_source_rows ON analysis_rows(import_id);
CREATE TABLE IF NOT EXISTS app_users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    username text NOT NULL UNIQUE CHECK (username ~ '^[a-z0-9][a-z0-9_.-]{2,63}$'),
    password_hash text NOT NULL,
    role text NOT NULL CHECK (role IN ('administrator','public_analyst')),
    disabled boolean NOT NULL DEFAULT false,
    must_change_password boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS app_sessions (
    token_hash text PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES app_users(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT now() + interval '12 hours'
);
CREATE INDEX IF NOT EXISTS app_sessions_user ON app_sessions(user_id);
CREATE TABLE IF NOT EXISTS app_login_limits (
    bucket text PRIMARY KEY,
    attempts integer NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE TABLE IF NOT EXISTS app_auth_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id bigint REFERENCES app_users(id),
    subject_id bigint REFERENCES app_users(id),
    action text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE app_users ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
CREATE TABLE IF NOT EXISTS app_profiles (
    user_id bigint PRIMARY KEY REFERENCES app_users(id) ON DELETE CASCADE,
    profile jsonb NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(profile)='object')
);
CREATE INDEX IF NOT EXISTS app_auth_login_history ON app_auth_events(subject_id,created_at DESC) WHERE action='login';

CREATE INDEX IF NOT EXISTS analysis_launch_identity ON analysis_rows ((data->>'id'),import_id) WHERE data ? 'id';

-- Remove the unshipped contact-form prototype. Contact is direct email only.
DROP TABLE IF EXISTS contact_rate_limits;

CREATE INDEX IF NOT EXISTS analysis_supgp_object ON analysis_rows ((data->>'NORAD_CAT_ID'),import_id) WHERE data ? 'NORAD_CAT_ID';

-- Raw-file lifecycle is independent of orbital/source history and pull schedules.
CREATE TABLE IF NOT EXISTS snapshot_retention_state (
 archive_root text PRIMARY KEY,
 interval_seconds bigint NOT NULL,
 next_run timestamptz NOT NULL,
 last_started timestamptz,
 last_finished timestamptz,
 last_report jsonb,
 last_error text NOT NULL DEFAULT ''
);

-- Private analysis documents are separate from shared catalog/source history.
CREATE TABLE IF NOT EXISTS saved_investigations (
 owner_id bigint NOT NULL REFERENCES app_users(id) ON DELETE CASCADE,
 id text NOT NULL,
 title text NOT NULL,
 run_count integer NOT NULL CHECK(run_count BETWEEN 1 AND 10),
 payload_bytes bigint NOT NULL CHECK(payload_bytes BETWEEN 1 AND 67108864),
 revision text NOT NULL,
 document json NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,id)
);
CREATE INDEX IF NOT EXISTS saved_investigations_owner_updated ON saved_investigations(owner_id,updated_at DESC,id);

-- Account-owned reusable observing sites and single exterior-ring Earth regions.
CREATE TABLE IF NOT EXISTS saved_locations (
 owner_id bigint NOT NULL REFERENCES app_users(id) ON DELETE CASCADE,
 id text NOT NULL,
 name text NOT NULL,
 revision text NOT NULL,
 document jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,id)
);

CREATE TABLE IF NOT EXISTS watchlists (
 owner_id bigint NOT NULL REFERENCES app_users(id), id text NOT NULL, name text NOT NULL,
 notes text NOT NULL DEFAULT '', object_ids bigint[] NOT NULL CHECK(cardinality(object_ids) BETWEEN 1 AND 200),
 revision text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,id)
);
CREATE TABLE IF NOT EXISTS alert_rules (
 owner_id bigint NOT NULL, id text NOT NULL, watchlist_id text NOT NULL,
 name text NOT NULL, kind text NOT NULL CHECK(kind IN ('conjunction','orbital-change','low-perigee')),
 enabled boolean NOT NULL, settings jsonb NOT NULL, revision text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(owner_id,id), FOREIGN KEY(owner_id,watchlist_id) REFERENCES watchlists(owner_id,id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS alert_jobs (
 owner_id bigint NOT NULL, rule_id text NOT NULL, initialized boolean NOT NULL DEFAULT false,
 cursor bigint NOT NULL DEFAULT 0, next_run timestamptz NOT NULL DEFAULT now(),
 failures integer NOT NULL DEFAULT 0, last_started timestamptz, last_finished timestamptz,
 last_error text NOT NULL DEFAULT '', summary jsonb NOT NULL DEFAULT '{}'::jsonb,
 PRIMARY KEY(owner_id,rule_id), FOREIGN KEY(owner_id,rule_id) REFERENCES alert_rules(owner_id,id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS alert_conditions (
 owner_id bigint NOT NULL, rule_id text NOT NULL, key text NOT NULL, state jsonb NOT NULL,
 PRIMARY KEY(owner_id,rule_id,key), FOREIGN KEY(owner_id,rule_id) REFERENCES alert_rules(owner_id,id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS alert_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, owner_id bigint NOT NULL, rule_id text NOT NULL,
 event_key text NOT NULL, kind text NOT NULL, title text NOT NULL, object_ids bigint[] NOT NULL,
 event_at timestamptz NOT NULL, evidence jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 read_at timestamptz, acknowledged_at timestamptz,
 FOREIGN KEY(owner_id,rule_id) REFERENCES alert_rules(owner_id,id) ON DELETE CASCADE,
 UNIQUE(owner_id,rule_id,event_key)
);
CREATE INDEX IF NOT EXISTS alert_inbox ON alert_events(owner_id,id DESC);
-- Importers serialize on advisory lock 72819302. Notifications therefore share
-- their commit ordering; a cursor never skips an uncommitted earlier import.
CREATE TABLE IF NOT EXISTS alert_source_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, family text NOT NULL, import_id bigint NOT NULL,
 source text NOT NULL, sha256 text NOT NULL, imported_at timestamptz NOT NULL,
 UNIQUE(family,import_id)
);
CREATE INDEX IF NOT EXISTS alert_source_family ON alert_source_events(family,id);
CREATE OR REPLACE FUNCTION enqueue_alert_source() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='imports' THEN
  IF NEW.historical THEN RETURN NEW; END IF;
  INSERT INTO alert_source_events(family,import_id,source,sha256,imported_at) VALUES('omm',NEW.id,NEW.source,NEW.sha256,NEW.imported_at) ON CONFLICT DO NOTHING;
 ELSIF NEW.kind='socrates' THEN
  INSERT INTO alert_source_events(family,import_id,source,sha256,imported_at) VALUES('socrates',NEW.id,NEW.source,NEW.sha256,NEW.imported_at) ON CONFLICT DO NOTHING;
 END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS alerts_omm_import ON imports;
CREATE TRIGGER alerts_omm_import AFTER UPDATE OF record_count ON imports FOR EACH ROW WHEN (OLD.record_count=0 AND NEW.record_count>0) EXECUTE FUNCTION enqueue_alert_source();
DROP TRIGGER IF EXISTS alerts_report_import ON enrichment_imports;
CREATE TRIGGER alerts_report_import AFTER UPDATE OF record_count ON enrichment_imports FOR EACH ROW WHEN (OLD.record_count=0 AND NEW.record_count>0) EXECUTE FUNCTION enqueue_alert_source();
CREATE TABLE IF NOT EXISTS alert_processor_state (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton), enabled boolean NOT NULL,
 browser_poll_seconds integer NOT NULL, worker_poll_seconds integer NOT NULL, last_poll timestamptz, last_error text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS analysis_weather_time ON analysis_rows ((coalesce(data->>'observed_at',data->>'issued_at')),import_id) WHERE data ? 'observed_at' OR data ? 'issued_at';

-- Source-specific adapted SatNOGS dataset, distributed under CC BY-SA 4.0.
CREATE TABLE IF NOT EXISTS satnogs_records (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 import_id bigint NOT NULL REFERENCES enrichment_imports(id),
 row_number integer NOT NULL,
 data jsonb NOT NULL,
 UNIQUE(import_id,row_number)
);
CREATE INDEX IF NOT EXISTS satnogs_record_object ON satnogs_records ((data->>'norad_cat_id'),import_id);

ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS family text NOT NULL DEFAULT '';
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS reason text NOT NULL DEFAULT '';
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS blocked_by text NOT NULL DEFAULT '';
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS duration_ms bigint NOT NULL DEFAULT 0;
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS halted boolean;
ALTER TABLE pull_runs ADD COLUMN IF NOT EXISTS diagnostics jsonb NOT NULL DEFAULT '{}';
ALTER TABLE schedule_state ADD COLUMN IF NOT EXISTS last_outcome text NOT NULL DEFAULT '';
ALTER TABLE schedule_state ADD COLUMN IF NOT EXISTS last_reason text NOT NULL DEFAULT '';
ALTER TABLE schedule_state ADD COLUMN IF NOT EXISTS blocked_by text NOT NULL DEFAULT '';

-- Private source material: never join this table into public enrichment/fusion.
CREATE TABLE IF NOT EXISTS discos_records (
 import_id bigint NOT NULL REFERENCES enrichment_imports(id),
 discos_id text NOT NULL,
 norad_id bigint,
 designator text NOT NULL,
 properties jsonb NOT NULL,
 PRIMARY KEY(import_id,discos_id)
);
CREATE INDEX IF NOT EXISTS discos_object_lookup ON discos_records(norad_id,import_id);
CREATE TABLE IF NOT EXISTS discos_request_state (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 next_eligible timestamptz NOT NULL
);

-- Recovery addresses are verified independently of editable profile data.
ALTER TABLE app_users ADD COLUMN IF NOT EXISTS recovery_email text UNIQUE;
ALTER TABLE app_users ADD COLUMN IF NOT EXISTS reset_digest text;
ALTER TABLE app_users ADD COLUMN IF NOT EXISTS reset_until timestamptz;
CREATE TABLE IF NOT EXISTS app_signup_codes (
    email_digest text PRIMARY KEY,
    code_digest text NOT NULL,
    expires_at timestamptz NOT NULL
);
