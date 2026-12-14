-- name: FindDirectConversation :one
SELECT c.id, c.type, c.name, c.avatar_url, c.created_by, c.ai_enabled, c.encryption_mode, c.last_sequence, c.created_at, c.updated_at, c.e2ee_epoch
FROM conversations c
JOIN conversation_members m1 ON m1.conversation_id = c.id AND m1.user_id = sqlc.arg(user_a)::uuid AND m1.left_at IS NULL
JOIN conversation_members m2 ON m2.conversation_id = c.id AND m2.user_id = sqlc.arg(user_b)::uuid AND m2.left_at IS NULL
WHERE c.type = 'direct'
LIMIT 1;

-- name: CreateConversation :one
INSERT INTO conversations (type, name, avatar_url, created_by, ai_enabled, encryption_mode)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, type, name, avatar_url, created_by, ai_enabled, encryption_mode, last_sequence, created_at, updated_at, e2ee_epoch;

-- name: AddConversationMember :exec
INSERT INTO conversation_members (conversation_id, user_id, role, consent_status)
VALUES ($1, $2, $3, $4)
ON CONFLICT (conversation_id, user_id) WHERE left_at IS NULL DO NOTHING;

-- name: GetConversationForMember :one
SELECT
    c.id,
    c.type,
    c.name,
    c.avatar_url,
    c.created_by,
    c.ai_enabled,
    c.encryption_mode,
    c.last_sequence,
    c.created_at,
    c.updated_at,
    m.role AS my_role,
    m.consent_status AS my_consent_status
FROM conversations c
JOIN conversation_members m ON m.conversation_id = c.id AND m.user_id = $2 AND m.left_at IS NULL
WHERE c.id = $1;

-- name: ListUserConversations :many
SELECT
    c.id,
    c.type,
    c.name,
    c.avatar_url,
    c.ai_enabled,
    c.encryption_mode,
    c.updated_at,
    m.role AS my_role,
    GREATEST(c.last_sequence - COALESCE(read_msg.sequence_number, 0), 0)::bigint AS unread_count,
    COALESCE(peer.username, '')::text AS peer_username,
    COALESCE(peer.display_name, '')::text AS peer_display_name,
    COALESCE(peer.avatar_url, '')::text AS peer_avatar_url,
    cc.category_id,
    COALESCE(cat.name, '')::text AS category_name
FROM conversations c
JOIN conversation_members m ON m.conversation_id = c.id AND m.user_id = $1 AND m.left_at IS NULL
LEFT JOIN messages read_msg ON read_msg.id = m.last_read_message_id
LEFT JOIN conversation_categories cc ON cc.conversation_id = c.id AND cc.user_id = $1
LEFT JOIN categories cat ON cat.id = cc.category_id
LEFT JOIN LATERAL (
    SELECT u.username, u.display_name, u.avatar_url
    FROM conversation_members pm
    JOIN users u ON u.id = pm.user_id
    WHERE pm.conversation_id = c.id
      AND pm.user_id <> $1
      AND pm.left_at IS NULL
      AND c.type = 'direct'
    LIMIT 1
) peer ON true
ORDER BY c.updated_at DESC
LIMIT 50;

-- name: UpdateConversation :one
UPDATE conversations
SET name = $2, avatar_url = $3, updated_at = now()
WHERE id = $1
RETURNING id, type, name, avatar_url, created_by, ai_enabled, encryption_mode, last_sequence, created_at, updated_at, e2ee_epoch;

-- name: GetActiveMember :one
SELECT id, conversation_id, user_id, role, joined_at, consent_status, last_read_message_id
FROM conversation_members
WHERE conversation_id = $1 AND user_id = $2 AND left_at IS NULL;

-- name: ListConversationMembers :many
SELECT
    u.id AS user_id,
    u.username,
    u.display_name,
    u.avatar_url,
    m.role,
    m.joined_at
FROM conversation_members m
JOIN users u ON u.id = m.user_id
WHERE m.conversation_id = $1
  AND m.left_at IS NULL
  AND u.deleted_at IS NULL
ORDER BY m.joined_at ASC;

-- name: UpdateMemberRole :execrows
UPDATE conversation_members
SET role = $3
WHERE conversation_id = $1 AND user_id = $2 AND left_at IS NULL;

-- name: RemoveConversationMember :execrows
UPDATE conversation_members
SET left_at = now()
WHERE conversation_id = $1 AND user_id = $2 AND left_at IS NULL;

-- name: CountActiveOwners :one
SELECT COUNT(*)::int
FROM conversation_members
WHERE conversation_id = $1 AND role = 'owner' AND left_at IS NULL;

-- name: CountActiveMembers :one
SELECT COUNT(*)::int
FROM conversation_members
WHERE conversation_id = $1 AND left_at IS NULL;
