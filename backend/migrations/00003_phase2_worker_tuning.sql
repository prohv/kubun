-- +goose Up
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_processing_jobs_active_idempotency;

CREATE UNIQUE INDEX idx_processing_jobs_pending_idempotency
    ON processing_jobs (conversation_id, idempotency_key)
    WHERE status = 'pending';

ALTER TABLE ai_usage
    ALTER COLUMN user_id DROP NOT NULL;

ALTER TABLE ai_usage
    DROP CONSTRAINT IF EXISTS ai_usage_status_check;

ALTER TABLE ai_usage
    ADD CONSTRAINT ai_usage_status_check
    CHECK (status IN ('queued', 'succeeded', 'failed', 'skipped'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE ai_usage
    DROP CONSTRAINT IF EXISTS ai_usage_status_check;

DELETE FROM ai_usage WHERE status = 'queued';

ALTER TABLE ai_usage
    ADD CONSTRAINT ai_usage_status_check
    CHECK (status IN ('succeeded', 'failed', 'skipped'));

ALTER TABLE ai_usage
    ALTER COLUMN user_id SET NOT NULL;

DROP INDEX IF EXISTS idx_processing_jobs_pending_idempotency;

CREATE UNIQUE INDEX idx_processing_jobs_active_idempotency
    ON processing_jobs (conversation_id, idempotency_key)
    WHERE status IN ('pending', 'processing');

-- +goose StatementEnd
