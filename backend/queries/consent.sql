-- name: GetConversationAISettings :one
SELECT
    c.id AS conversation_id,
    c.type,
    c.ai_enabled,
    c.encryption_mode,
    cm.role AS viewer_role,
    cm.consent_status AS viewer_consent_status,
    COUNT(all_cm.id) FILTER (WHERE all_cm.left_at IS NULL)::bigint AS active_member_count,
    COUNT(all_cm.id) FILTER (WHERE all_cm.left_at IS NULL AND all_cm.consent_status = 'granted')::bigint AS granted_member_count,
    COUNT(all_cm.id) FILTER (WHERE all_cm.left_at IS NULL AND all_cm.consent_status = 'revoked')::bigint AS revoked_member_count
FROM conversations c
JOIN conversation_members cm
    ON cm.conversation_id = c.id
   AND cm.user_id = $2
   AND cm.left_at IS NULL
LEFT JOIN conversation_members all_cm
    ON all_cm.conversation_id = c.id
WHERE c.id = $1
GROUP BY c.id, c.type, c.ai_enabled, c.encryption_mode, cm.role, cm.consent_status;

-- name: UpdateConversationAIEnabled :one
UPDATE conversations c
SET
    ai_enabled = $3,
    encryption_mode = CASE WHEN $3 THEN 'server_managed' ELSE 'e2ee' END,
    updated_at = now()
FROM conversation_members cm
WHERE c.id = $1
  AND cm.conversation_id = c.id
  AND cm.user_id = $2
  AND cm.left_at IS NULL
  AND (c.type = 'direct' OR cm.role IN ('owner', 'admin'))
RETURNING c.id, c.type, c.ai_enabled, c.encryption_mode, c.updated_at;

-- name: UpdateMemberConsent :one
UPDATE conversation_members
SET consent_status = $3
WHERE conversation_id = $1
  AND user_id = $2
  AND left_at IS NULL
RETURNING conversation_id, user_id, consent_status;

-- name: InsertConsentRecord :one
INSERT INTO consent_records (conversation_id, user_id, consent_version, status)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListConsentRecordsForUser :many
SELECT *
FROM consent_records
WHERE conversation_id = $1 AND user_id = $2
ORDER BY created_at DESC
LIMIT $3;

-- name: GetConversationAIEligibility :one
SELECT
    c.id AS conversation_id,
    c.type,
    c.ai_enabled,
    c.encryption_mode,
    COUNT(cm.id) FILTER (WHERE cm.left_at IS NULL)::bigint AS active_member_count,
    COUNT(cm.id) FILTER (WHERE cm.left_at IS NULL AND cm.consent_status = 'granted')::bigint AS granted_member_count,
    COUNT(cm.id) FILTER (WHERE cm.left_at IS NULL AND cm.consent_status = 'revoked')::bigint AS revoked_member_count
FROM conversations c
LEFT JOIN conversation_members cm
    ON cm.conversation_id = c.id
WHERE c.id = $1
GROUP BY c.id, c.type, c.ai_enabled, c.encryption_mode;
