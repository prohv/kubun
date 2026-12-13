-- name: PingDB :one
SELECT 1::int AS ok;

-- name: GetUserByID :one
SELECT id, username, display_name, avatar_url, created_at, updated_at
FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetUserWithEmailByID :one
SELECT id, username, display_name, email, avatar_url, created_at, updated_at
FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: SetUsername :one
UPDATE users
SET username = $2, updated_at = now()
WHERE id = $1 AND username IS NULL AND deleted_at IS NULL
RETURNING id, username, display_name, email, avatar_url, created_at, updated_at;

-- name: UpdateUserProfile :one
UPDATE users
SET display_name = $2, avatar_url = $3, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL
RETURNING id, username, display_name, email, avatar_url, created_at, updated_at;

-- name: LookupUsersByUsername :many
SELECT id, username, display_name, avatar_url
FROM users
WHERE username IS NOT NULL
  AND deleted_at IS NULL
  AND LOWER(username) LIKE LOWER(sqlc.arg(query)::text) || '%'
ORDER BY LOWER(username) ASC
LIMIT 20;
