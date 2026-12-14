-- name: GetOAuthAccount :one
SELECT u.id, u.username, u.display_name, u.email, u.avatar_url
FROM oauth_accounts oa
JOIN users u ON u.id = oa.user_id
WHERE oa.provider = $1
  AND oa.provider_subject = $2
  AND u.deleted_at IS NULL;

-- name: GetUserByEmail :one
SELECT id, username, display_name, email, avatar_url
FROM users
WHERE LOWER(email) = LOWER($1)
  AND deleted_at IS NULL;

-- name: CreateUserFromOAuth :one
INSERT INTO users (email, display_name, avatar_url)
VALUES ($1, $2, $3)
RETURNING id, username, display_name, email, avatar_url;

-- name: CreateOAuthAccount :exec
INSERT INTO oauth_accounts (user_id, provider, provider_subject)
VALUES ($1, $2, $3)
ON CONFLICT (provider, provider_subject) DO NOTHING;

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, expires_at)
VALUES ($1, $2, $3)
RETURNING id, user_id, expires_at, created_at;

-- name: GetActiveSessionWithUser :one
SELECT
    s.id AS session_id,
    s.expires_at,
    u.id AS user_id,
    u.username,
    u.display_name,
    u.email,
    u.avatar_url
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1
  AND s.revoked_at IS NULL
  AND s.expires_at > now()
  AND u.deleted_at IS NULL;

-- name: RevokeSessionByTokenHash :exec
UPDATE sessions
SET revoked_at = now()
WHERE token_hash = $1 AND revoked_at IS NULL;

-- name: RevokeAllUserSessions :exec
UPDATE sessions
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteExpiredSessionsBatch :execrows
DELETE FROM sessions
WHERE id IN (
    SELECT id
    FROM sessions
    WHERE expires_at < now() - interval '1 day'
       OR (revoked_at IS NOT NULL AND revoked_at < now() - interval '7 days')
    LIMIT $1
);
