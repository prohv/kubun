-- name: UpsertPendingProcessingJob :one
INSERT INTO processing_jobs (job_type, conversation_id, idempotency_key, payload, available_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (conversation_id, idempotency_key) WHERE status = 'pending'
DO UPDATE SET
    job_type = CASE
        WHEN EXCLUDED.job_type = 'manual_refresh' THEN 'manual_refresh'
        ELSE processing_jobs.job_type
    END,
    payload = CASE
        WHEN EXCLUDED.job_type = 'manual_refresh' THEN EXCLUDED.payload
        ELSE processing_jobs.payload
    END,
    available_at = CASE
        WHEN EXCLUDED.available_at <= now() OR processing_jobs.available_at <= now()
            THEN LEAST(processing_jobs.available_at, EXCLUDED.available_at)
        ELSE GREATEST(processing_jobs.available_at, EXCLUDED.available_at)
    END,
    updated_at = now()
RETURNING *;

-- name: GetNextPendingAvailableAt :one
SELECT available_at
FROM processing_jobs
WHERE status = 'pending' AND available_at > now()
ORDER BY available_at ASC
LIMIT 1;

-- name: ClaimNextProcessingJob :one
WITH next_job AS (
    SELECT id
    FROM processing_jobs
    WHERE (status = 'pending' AND available_at <= now())
       OR (status = 'processing' AND locked_until < now())
    ORDER BY available_at ASC, created_at ASC
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
UPDATE processing_jobs pj
SET
    status = 'processing',
    attempts = pj.attempts + 1,
    locked_until = now() + (sqlc.arg(lock_seconds)::int * interval '1 second'),
    updated_at = now()
FROM next_job
WHERE pj.id = next_job.id
RETURNING pj.*;

-- name: CompleteProcessingJob :exec
UPDATE processing_jobs
SET
    status = 'completed',
    locked_until = NULL,
    last_error_code = '',
    updated_at = now()
WHERE id = $1;

-- name: FailProcessingJob :one
UPDATE processing_jobs
SET
    status = CASE WHEN attempts >= sqlc.arg(max_attempts)::int THEN 'dead_letter' ELSE 'pending' END,
    available_at = CASE WHEN attempts >= sqlc.arg(max_attempts)::int THEN available_at ELSE now() + (sqlc.arg(backoff_seconds)::int * interval '1 second') END,
    locked_until = NULL,
    last_error_code = LEFT(sqlc.arg(error_code)::text, 64),
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: GetAIProcessingState :one
SELECT *
FROM ai_processing_state
WHERE conversation_id = $1;

-- name: AdvanceAIProcessingCursor :one
INSERT INTO ai_processing_state (
    conversation_id, last_processed_sequence, last_successful_at, processing_status, updated_at
)
VALUES ($1, $2, now(), 'idle', now())
ON CONFLICT (conversation_id) DO UPDATE
SET
    last_processed_sequence = GREATEST(ai_processing_state.last_processed_sequence, EXCLUDED.last_processed_sequence),
    last_successful_at = now(),
    processing_status = 'idle',
    updated_at = now()
RETURNING *;

-- name: GetIntelligenceSnapshot :one
SELECT *
FROM intelligence_snapshots
WHERE conversation_id = $1;

-- name: ListMessagesForAIProcessing :many
SELECT
    m.id,
    m.conversation_id,
    m.sender_id,
    u.username AS sender_username,
    u.display_name AS sender_display_name,
    m.sequence_number,
    m.message_type,
    m.encryption_mode,
    m.body,
    m.created_at
FROM messages m
JOIN users u ON u.id = m.sender_id
WHERE m.conversation_id = $1
  AND m.sequence_number > $2
  AND m.deleted_at IS NULL
  AND m.encryption_mode = 'server_managed'
ORDER BY m.sequence_number ASC
LIMIT $3;

-- name: UpsertIntelligenceSnapshot :one
INSERT INTO intelligence_snapshots (
    conversation_id, structured_payload, version, source_sequence_start, source_sequence_end, generated_at
)
VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (conversation_id) DO UPDATE
SET
    structured_payload = EXCLUDED.structured_payload,
    version = intelligence_snapshots.version + 1,
    source_sequence_start = EXCLUDED.source_sequence_start,
    source_sequence_end = EXCLUDED.source_sequence_end,
    generated_at = now()
RETURNING *;

-- name: GetConversationIntelligence :one
SELECT
    c.id AS conversation_id,
    c.type AS conversation_type,
    c.name AS conversation_name,
    c.ai_enabled,
    c.encryption_mode,
    c.last_sequence AS latest_sequence,
    cc.category_id,
    COALESCE(cat.name, '')::text AS category_name,
    COALESCE(aps.last_processed_sequence, 0)::bigint AS last_processed_sequence,
    aps.last_successful_at,
    COALESCE((
        SELECT pj.status
        FROM processing_jobs pj
        WHERE pj.conversation_id = c.id
          AND pj.status IN ('pending', 'processing')
        ORDER BY CASE pj.status WHEN 'processing' THEN 0 ELSE 1 END
        LIMIT 1
    ), 'idle')::text AS job_status,
    snap.id AS snapshot_id,
    snap.structured_payload,
    snap.version AS snapshot_version,
    snap.source_sequence_start,
    snap.source_sequence_end,
    snap.generated_at
FROM conversations c
JOIN conversation_members cm
    ON cm.conversation_id = c.id
   AND cm.user_id = $2
   AND cm.left_at IS NULL
LEFT JOIN conversation_categories cc
    ON cc.conversation_id = c.id
   AND cc.user_id = $2
LEFT JOIN categories cat
    ON cat.id = cc.category_id
LEFT JOIN ai_processing_state aps
    ON aps.conversation_id = c.id
LEFT JOIN intelligence_snapshots snap
    ON snap.conversation_id = c.id
WHERE c.id = $1;

-- name: ListGlobalIntelligence :many
SELECT
    c.id AS conversation_id,
    c.type AS conversation_type,
    c.name AS conversation_name,
    c.ai_enabled,
    c.last_sequence AS latest_sequence,
    cc.category_id,
    COALESCE(cat.name, '')::text AS category_name,
    aps.last_successful_at,
    COALESCE((
        SELECT pj.status
        FROM processing_jobs pj
        WHERE pj.conversation_id = c.id
          AND pj.status IN ('pending', 'processing')
        ORDER BY CASE pj.status WHEN 'processing' THEN 0 ELSE 1 END
        LIMIT 1
    ), 'idle')::text AS job_status,
    snap.id AS snapshot_id,
    snap.structured_payload,
    snap.version AS snapshot_version,
    snap.source_sequence_start,
    snap.source_sequence_end,
    snap.generated_at
FROM conversation_members cm
JOIN conversations c
    ON c.id = cm.conversation_id
LEFT JOIN conversation_categories cc
    ON cc.conversation_id = c.id
   AND cc.user_id = cm.user_id
LEFT JOIN categories cat
    ON cat.id = cc.category_id
LEFT JOIN ai_processing_state aps
    ON aps.conversation_id = c.id
JOIN intelligence_snapshots snap
    ON snap.conversation_id = c.id
WHERE cm.user_id = $1
  AND cm.left_at IS NULL
  AND c.ai_enabled = TRUE
  AND c.encryption_mode <> 'e2ee'
  AND (sqlc.narg(category_id)::uuid IS NULL OR cc.category_id = sqlc.narg(category_id)::uuid)
ORDER BY snap.generated_at DESC
LIMIT $2;

-- name: AcquireUserAdvisoryLock :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(user_id)::text, 0));

-- name: InsertAIUsage :one
INSERT INTO ai_usage (user_id, conversation_id, request_type, token_usage, status)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: CountManualRefreshesLast24h :one
SELECT COUNT(*)::bigint AS used_count
FROM ai_usage
WHERE user_id = $1
  AND request_type = 'manual_refresh'
  AND status IN ('queued', 'succeeded', 'failed')
  AND created_at >= now() - interval '24 hours';

-- name: GetAIUsageSummaryLast24h :one
SELECT
    COUNT(*) FILTER (WHERE request_type = 'manual_refresh' AND status IN ('queued', 'succeeded', 'failed'))::bigint AS manual_refresh_used,
    COALESCE(SUM(token_usage), 0)::bigint AS total_tokens_24h
FROM ai_usage
WHERE user_id = $1
  AND created_at >= now() - interval '24 hours';
