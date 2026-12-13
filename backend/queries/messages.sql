-- name: NextConversationSequence :one
UPDATE conversations
SET last_sequence = last_sequence + 1, updated_at = now()
WHERE id = $1
RETURNING last_sequence;

-- name: InsertMessage :one
INSERT INTO messages (conversation_id, sender_id, sequence_number, message_type, body, reply_to_message_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, conversation_id, sender_id, sequence_number, message_type, body, reply_to_message_id, created_at, edited_at, deleted_at;

-- name: ListMessagesBefore :many
SELECT
    m.id,
    m.conversation_id,
    m.sender_id,
    COALESCE(u.username, '')::text AS sender_username,
    u.display_name AS sender_display_name,
    u.avatar_url AS sender_avatar_url,
    m.sequence_number,
    m.message_type,
    CASE WHEN m.deleted_at IS NOT NULL THEN '' ELSE m.body END::text AS body,
    m.reply_to_message_id,
    m.created_at,
    m.edited_at,
    m.deleted_at
FROM messages m
JOIN users u ON u.id = m.sender_id
WHERE m.conversation_id = sqlc.arg(conversation_id)::uuid
  AND (sqlc.arg(before_seq)::bigint = 0 OR m.sequence_number < sqlc.arg(before_seq)::bigint)
ORDER BY m.sequence_number DESC
LIMIT 50;

-- name: GetMessageForMember :one
SELECT
    m.id,
    m.conversation_id,
    m.sender_id,
    m.sequence_number,
    m.message_type,
    m.body,
    m.deleted_at
FROM messages m
JOIN conversation_members cm
  ON cm.conversation_id = m.conversation_id
 AND cm.user_id = $2
 AND cm.left_at IS NULL
WHERE m.id = $1;

-- name: UpdateMessageBody :one
UPDATE messages
SET body = $2, edited_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, conversation_id, sender_id, sequence_number, message_type, body, reply_to_message_id, created_at, edited_at, deleted_at;

-- name: SoftDeleteMessage :one
UPDATE messages
SET body = '', deleted_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, conversation_id, sender_id, sequence_number, message_type, body, reply_to_message_id, created_at, edited_at, deleted_at;

-- name: GetLatestMessageInConversation :one
SELECT id, sequence_number
FROM messages
WHERE conversation_id = $1
ORDER BY sequence_number DESC
LIMIT 1;

-- name: GetMessageSequenceInConversation :one
SELECT id, sequence_number
FROM messages
WHERE id = $1 AND conversation_id = $2;

-- name: AdvanceReadCursor :exec
UPDATE conversation_members cm
SET last_read_message_id = sqlc.arg(message_id)::uuid
FROM conversations c
WHERE cm.conversation_id = sqlc.arg(conversation_id)::uuid
  AND cm.user_id = sqlc.arg(user_id)::uuid
  AND cm.left_at IS NULL
  AND c.id = cm.conversation_id
  AND (
    cm.last_read_message_id IS NULL
    OR COALESCE((SELECT m.sequence_number FROM messages m WHERE m.id = cm.last_read_message_id), 0) < sqlc.arg(target_seq)::bigint
  );

-- name: GetConversationUnread :one
SELECT
    GREATEST(c.last_sequence - COALESCE(read_msg.sequence_number, 0), 0)::bigint AS unread_count,
    c.last_sequence,
    cm.last_read_message_id
FROM conversations c
JOIN conversation_members cm
  ON cm.conversation_id = c.id
 AND cm.user_id = $2
 AND cm.left_at IS NULL
LEFT JOIN messages read_msg ON read_msg.id = cm.last_read_message_id
WHERE c.id = $1;

-- name: ListActiveMemberIDs :many
SELECT user_id
FROM conversation_members
WHERE conversation_id = $1 AND left_at IS NULL;
