-- name: CreateUserDevice :one
INSERT INTO user_devices (user_id, device_label, identity_pub_key)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetActiveUserDevice :one
SELECT *
FROM user_devices
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: ListActiveUserDevices :many
SELECT *
FROM user_devices
WHERE user_id = $1 AND revoked_at IS NULL
ORDER BY created_at DESC
LIMIT 20;

-- name: RevokeUserDevice :one
UPDATE user_devices
SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
RETURNING id;

-- name: InsertKeyPackage :one
INSERT INTO e2ee_key_packages (user_id, device_id, key_package)
VALUES ($1, $2, $3)
RETURNING id, user_id, device_id, created_at;

-- name: CountAvailableKeyPackages :one
SELECT COUNT(*)::bigint AS available_count
FROM e2ee_key_packages
WHERE user_id = $1 AND device_id = $2 AND consumed_at IS NULL;

-- name: ClaimKeyPackagesForUser :many
WITH chosen AS (
    SELECT DISTINCT ON (kp.device_id) kp.id
    FROM e2ee_key_packages kp
    JOIN user_devices ud ON ud.id = kp.device_id
    WHERE kp.user_id = $1
      AND kp.consumed_at IS NULL
      AND ud.revoked_at IS NULL
    ORDER BY kp.device_id, kp.created_at ASC
    FOR UPDATE OF kp SKIP LOCKED
)
UPDATE e2ee_key_packages kp
SET consumed_at = now()
FROM chosen
WHERE kp.id = chosen.id
RETURNING kp.id, kp.user_id, kp.device_id, kp.key_package;

-- name: SharesConversationWithUser :one
SELECT EXISTS (
    SELECT 1
    FROM conversation_members cm1
    JOIN conversation_members cm2 ON cm2.conversation_id = cm1.conversation_id
    WHERE cm1.user_id = $1
      AND cm2.user_id = $2
      AND cm1.left_at IS NULL
      AND cm2.left_at IS NULL
) AS shares_conversation;

-- name: GetConversationE2EEState :one
SELECT c.id, c.type, c.ai_enabled, c.encryption_mode, c.e2ee_epoch
FROM conversations c
JOIN conversation_members cm
  ON cm.conversation_id = c.id
 AND cm.user_id = $2
 AND cm.left_at IS NULL
WHERE c.id = $1;

-- name: AdvanceConversationEpoch :one
UPDATE conversations
SET e2ee_epoch = e2ee_epoch + 1, updated_at = now()
WHERE id = $1 AND e2ee_epoch = $2
RETURNING e2ee_epoch;

-- name: InsertE2EECommit :one
INSERT INTO e2ee_commits (conversation_id, sender_device_id, epoch, commit_payload, welcome_payload)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListE2EECommitsSince :many
SELECT id, conversation_id, sender_device_id, epoch, commit_payload, welcome_payload, created_at
FROM e2ee_commits
WHERE conversation_id = $1
  AND epoch > $2
ORDER BY epoch ASC
LIMIT 100;
