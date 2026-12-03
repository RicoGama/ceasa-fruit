-- Catálogo do site institucional.

-- name: ListSiteItems :many
SELECT * FROM site_items ORDER BY position, lower(name);

-- name: ListActiveSiteItems :many
SELECT * FROM site_items WHERE active ORDER BY position, lower(name);

-- name: GetSiteItem :one
SELECT * FROM site_items WHERE id = @id;

-- name: CreateSiteItem :one
INSERT INTO site_items (name, category, description, select_option, line, position, active)
VALUES (@name, @category, sqlc.narg('description'), @select_option, sqlc.narg('line'),
        coalesce((SELECT max(position) FROM site_items), 0) + 10, @active)
RETURNING id;

-- name: UpdateSiteItem :execrows
UPDATE site_items
SET name = @name, category = @category, description = sqlc.narg('description'), select_option = @select_option,
    line = sqlc.narg('line'), active = @active, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: SetSiteItemPosition :exec
UPDATE site_items SET position = @position, updated_at = now() WHERE id = @id AND position <> @position;

-- name: GetSiteSync :one
SELECT * FROM site_sync WHERE id = 1;

-- name: SaveSiteSyncSuccess :exec
UPDATE site_sync SET last_hash = @last_hash, last_success_at = now(), last_attempt_at = now(), last_error = NULL WHERE id = 1;

-- name: SaveSiteSyncError :exec
UPDATE site_sync SET last_attempt_at = now(), last_error = @last_error, last_error_at = now() WHERE id = 1;

-- name: AuditSiteItemNames :many
SELECT id, name FROM site_items WHERE id = ANY (@ids::bigint[]);
