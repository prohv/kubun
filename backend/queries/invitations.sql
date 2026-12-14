-- name: CreateInvitation :one
INSERT INTO invitations (conversation_id, token_hash, created_by, expires_at, max_uses)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, conversation_id, created_by, expires_at, max_uses, use_count, created_at;

-- name: ListActiveInvitations :many
SELECT id, conversation_id, created_by, expires_at, max_uses, use_count, created_at
FROM invitations
WHERE conversation_id = $1
  AND revoked_at IS NULL
  AND expires_at > now()
ORDER BY created_at DESC
LIMIT 20;

-- name: RevokeInvitation :one
UPDATE invitations i
SET revoked_at = now()
FROM conversation_members m
WHERE i.id = $1
  AND i.revoked_at IS NULL
  AND m.conversation_id = i.conversation_id
  AND m.user_id = $2
  AND m.left_at IS NULL
  AND m.role IN ('owner', 'admin')
RETURNING i.id;

-- name: GetInvitationConversationByHash :one
SELECT conversation_id, revoked_at, expires_at, max_uses, use_count
FROM invitations
WHERE token_hash = $1;

-- name: ClaimInvitationByHash :one
UPDATE invitations
SET use_count = use_count + 1
WHERE token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > now()
  AND (max_uses IS NULL OR use_count < max_uses)
RETURNING conversation_id;

-- name: DeleteExpiredInvitationsBatch :execrows
DELETE FROM invitations
WHERE id IN (
    SELECT id
    FROM invitations
    WHERE expires_at < now() - interval '7 days'
       OR (revoked_at IS NOT NULL AND revoked_at < now() - interval '7 days')
    LIMIT $1
);
