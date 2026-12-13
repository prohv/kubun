-- +goose Up
-- +goose StatementBegin

CREATE TABLE categories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id UUID REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 32),
    color TEXT NOT NULL DEFAULT '' CHECK (char_length(color) <= 16),
    icon TEXT NOT NULL DEFAULT '' CHECK (char_length(icon) <= 32),
    is_default BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT chk_categories_default_owner
        CHECK ((is_default = TRUE AND owner_id IS NULL) OR (is_default = FALSE AND owner_id IS NOT NULL))
);

CREATE UNIQUE INDEX idx_categories_default_name
    ON categories (LOWER(btrim(name)))
    WHERE is_default = TRUE;

CREATE UNIQUE INDEX idx_categories_owner_name
    ON categories (owner_id, LOWER(btrim(name)))
    WHERE is_default = FALSE;

INSERT INTO categories (owner_id, name, is_default) VALUES
    (NULL, 'Work', TRUE),
    (NULL, 'Personal', TRUE),
    (NULL, 'Family', TRUE),
    (NULL, 'Fun', TRUE);

CREATE TABLE conversation_categories (
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category_id UUID NOT NULL REFERENCES categories(id) ON DELETE CASCADE,
    assigned_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, user_id)
);

CREATE INDEX idx_conversation_categories_user_category
    ON conversation_categories (user_id, category_id);

CREATE TABLE ai_processing_state (
    conversation_id UUID PRIMARY KEY REFERENCES conversations(id) ON DELETE CASCADE,
    last_processed_sequence BIGINT NOT NULL DEFAULT 0 CHECK (last_processed_sequence >= 0),
    last_successful_at TIMESTAMPTZ,
    processing_status TEXT NOT NULL DEFAULT 'idle'
        CHECK (processing_status IN ('idle', 'queued', 'processing', 'failed')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE intelligence_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL UNIQUE REFERENCES conversations(id) ON DELETE CASCADE,
    structured_payload JSONB NOT NULL,
    version INT NOT NULL DEFAULT 1 CHECK (version >= 1),
    source_sequence_start BIGINT NOT NULL CHECK (source_sequence_start >= 0),
    source_sequence_end BIGINT NOT NULL CHECK (source_sequence_end >= source_sequence_start),
    generated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_intelligence_snapshots_generated_at
    ON intelligence_snapshots (generated_at DESC);

CREATE TABLE processing_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    job_type TEXT NOT NULL
        CHECK (job_type IN ('incremental_intelligence', 'manual_refresh')),
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    idempotency_key TEXT NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 128),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'completed', 'failed', 'dead_letter')),
    attempts INT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ,
    last_error_code TEXT NOT NULL DEFAULT '' CHECK (char_length(last_error_code) <= 64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_processing_jobs_claimable
    ON processing_jobs (available_at, created_at)
    WHERE status IN ('pending', 'processing');

CREATE UNIQUE INDEX idx_processing_jobs_active_idempotency
    ON processing_jobs (conversation_id, idempotency_key)
    WHERE status IN ('pending', 'processing');

CREATE TABLE ai_usage (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    request_type TEXT NOT NULL
        CHECK (request_type IN ('background_incremental', 'manual_refresh')),
    token_usage INT NOT NULL DEFAULT 0 CHECK (token_usage >= 0),
    status TEXT NOT NULL
        CHECK (status IN ('succeeded', 'failed', 'skipped')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_ai_usage_manual_quota
    ON ai_usage (user_id, created_at DESC)
    WHERE request_type = 'manual_refresh';

CREATE INDEX idx_ai_usage_user_created
    ON ai_usage (user_id, created_at DESC);

CREATE TABLE consent_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    consent_version INT NOT NULL DEFAULT 1 CHECK (consent_version >= 1),
    status TEXT NOT NULL CHECK (status IN ('granted', 'revoked')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_consent_records_conv_user_created
    ON consent_records (conversation_id, user_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS consent_records;
DROP TABLE IF EXISTS ai_usage;
DROP TABLE IF EXISTS processing_jobs;
DROP TABLE IF EXISTS intelligence_snapshots;
DROP TABLE IF EXISTS ai_processing_state;
DROP TABLE IF EXISTS conversation_categories;
DROP TABLE IF EXISTS categories;

-- +goose StatementEnd
