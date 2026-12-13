-- name: PingDB :one
SELECT 1::int AS ok;

-- name: GetUserByID :one
SELECT id, username, display_name, avatar_url, created_at, updated_at
FROM users
WHERE id = $1 AND deleted_at IS NULL;
