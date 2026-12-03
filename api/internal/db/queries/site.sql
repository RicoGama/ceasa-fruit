-- Catálogo do site institucional: cada item é um produto do cadastro.
-- display_name: o nome no site (próprio ou o do produto).

-- name: ListSiteItems :many
SELECT s.*, concat_ws(' ', p.name, p.variety, p.grade)::text AS product_name, p.active AS product_active,
       coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade))::text AS display_name
FROM site_items s JOIN products p ON p.id = s.product_id
ORDER BY s.position, lower(coalesce(s.name, p.name));

-- Só o que aparece no site: item visível e produto ativo.
-- name: ListActiveSiteItems :many
SELECT s.*, coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade))::text AS display_name
FROM site_items s JOIN products p ON p.id = s.product_id
WHERE s.active AND p.active
ORDER BY s.position, lower(coalesce(s.name, p.name));

-- name: GetSiteItem :one
SELECT s.*, concat_ws(' ', p.name, p.variety, p.grade)::text AS product_name, p.active AS product_active,
       coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade))::text AS display_name
FROM site_items s JOIN products p ON p.id = s.product_id
WHERE s.id = @id;

-- Produtos ativos que ainda não estão no catálogo do site.
-- name: ListProductsOffSite :many
SELECT p.id, concat_ws(' ', p.name, p.variety, p.grade)::text AS name, p.category
FROM products p
WHERE p.active AND NOT EXISTS (SELECT 1 FROM site_items s WHERE s.product_id = p.id)
ORDER BY lower(p.name), lower(coalesce(p.variety, '')), lower(coalesce(p.grade, ''));

-- name: CreateSiteItem :one
INSERT INTO site_items (product_id, name, category, description, select_option, line, position, active)
VALUES (@product_id, sqlc.narg('name'), @category, sqlc.narg('description'), @select_option, sqlc.narg('line'),
        coalesce((SELECT max(position) FROM site_items), 0) + 10, @active)
RETURNING id;

-- name: UpdateSiteItem :execrows
UPDATE site_items
SET name = sqlc.narg('name'), category = @category, description = sqlc.narg('description'), select_option = @select_option,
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
SELECT s.id, coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade))::text AS name
FROM site_items s JOIN products p ON p.id = s.product_id
WHERE s.id = ANY (@ids::bigint[]);
