-- name: ListCategoriesForUser :many
SELECT *
FROM categories
WHERE is_default = TRUE OR owner_id = $1
ORDER BY is_default DESC, name ASC;

-- name: GetCategoryForUser :one
SELECT *
FROM categories
WHERE id = $1 AND (is_default = TRUE OR owner_id = $2);

-- name: CreateCategory :one
INSERT INTO categories (owner_id, name, color, icon, is_default)
VALUES ($1, btrim(sqlc.arg(name)::text), $2, $3, FALSE)
RETURNING *;

-- name: UpdateCategory :one
UPDATE categories
SET
    name = btrim(sqlc.arg(name)::text),
    color = $2,
    icon = $3,
    updated_at = now()
WHERE id = $1 AND owner_id = $4 AND is_default = FALSE
RETURNING *;

-- name: DeleteCategory :execrows
DELETE FROM categories
WHERE id = $1 AND owner_id = $2 AND is_default = FALSE;

-- name: AssignConversationCategory :one
INSERT INTO conversation_categories (conversation_id, user_id, category_id)
SELECT $1, $2, $3
WHERE EXISTS (
    SELECT 1
    FROM conversation_members cm
    WHERE cm.conversation_id = $1
      AND cm.user_id = $2
      AND cm.left_at IS NULL
)
AND EXISTS (
    SELECT 1
    FROM categories c
    WHERE c.id = $3
      AND (c.is_default = TRUE OR c.owner_id = $2)
)
ON CONFLICT (conversation_id, user_id) DO UPDATE
SET
    category_id = EXCLUDED.category_id,
    assigned_at = now()
RETURNING *;

-- name: ClearConversationCategory :execrows
DELETE FROM conversation_categories
WHERE conversation_id = $1 AND user_id = $2;
