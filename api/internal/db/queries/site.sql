-- Catálogo do site institucional: cada item é um produto do cadastro.
-- display_name: o nome no site (próprio ou o do produto).

-- name: ListSiteItems :many
-- Na ordem do site (sort_mode em site_sync). today_price: o preço do dia da
-- unidade de estoque (vazio = não publicado hoje).
SELECT s.*, concat_ws(' ', p.name, p.variety, p.grade)::text AS product_name, p.active AS product_active,
       coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade))::text AS display_name,
       dp.price AS today_price
FROM site_items s
JOIN products p ON p.id = s.product_id
CROSS JOIN (SELECT sort_mode FROM site_sync WHERE id = 1) cfg
LEFT JOIN daily_prices dp ON dp.product_id = p.id AND dp.unit_kind = 'stock' AND dp.line = 'conventional' AND dp.price_date = @today
ORDER BY CASE WHEN cfg.sort_mode = 'name' THEN coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade)) END COLLATE "pt-BR-x-icu",
         CASE WHEN cfg.sort_mode = 'price_asc' THEN dp.price END ASC NULLS LAST,
         CASE WHEN cfg.sort_mode = 'price_desc' THEN dp.price END DESC NULLS LAST,
         s.position, coalesce(s.name, p.name) COLLATE "pt-BR-x-icu";

-- Só o que aparece no site (item visível e produto ativo), na ordem do site.
-- name: ListActiveSiteItems :many
-- select_available: tem caixa Select livre (lotes Select − pedidos Select
-- confirmados); só conta para produto elegível.
SELECT s.*, coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade))::text AS display_name,
       p.select_eligible,
       (coalesce((SELECT sum(l.balance) FROM lots l WHERE l.product_id = p.id AND l.line = 'select' AND l.balance > 0 AND l.hold_reason IS NULL), 0)
        - coalesce((SELECT sum(i.stock_quantity) FROM sale_items i JOIN sales sa ON sa.id = i.sale_id
                    WHERE i.product_id = p.id AND i.line = 'select' AND sa.status = 'confirmed'), 0) > 0)::boolean AS select_available
FROM site_items s
JOIN products p ON p.id = s.product_id
CROSS JOIN (SELECT sort_mode FROM site_sync WHERE id = 1) cfg
LEFT JOIN daily_prices dp ON dp.product_id = p.id AND dp.unit_kind = 'stock' AND dp.line = 'conventional' AND dp.price_date = @today
WHERE s.active AND p.active
ORDER BY CASE WHEN cfg.sort_mode = 'name' THEN coalesce(s.name, concat_ws(' ', p.name, p.variety, p.grade)) END COLLATE "pt-BR-x-icu",
         CASE WHEN cfg.sort_mode = 'price_asc' THEN dp.price END ASC NULLS LAST,
         CASE WHEN cfg.sort_mode = 'price_desc' THEN dp.price END DESC NULLS LAST,
         s.position, coalesce(s.name, p.name) COLLATE "pt-BR-x-icu";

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
ORDER BY concat_ws(' ', p.name, p.variety, p.grade) COLLATE "pt-BR-x-icu";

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

-- Põe vários produtos no site de uma vez (no fim da lista, em ordem
-- alfabética do português: "Maçã" antes de "Manga"). Categoria no site: a informada ou, sem ela, ovos em Ovos e o
-- resto em Frutas. Ignora produtos inativos e os que já estão no site.
-- name: AddProductsToSite :execrows
INSERT INTO site_items (product_id, category, position)
SELECT p.id,
       coalesce(sqlc.narg('category')::text, CASE WHEN p.category = 'egg' THEN 'egg' ELSE 'fruit' END),
       (SELECT coalesce(max(position), 0) FROM site_items)
           + 10 * row_number() OVER (ORDER BY concat_ws(' ', p.name, p.variety, p.grade) COLLATE "pt-BR-x-icu")
FROM products p
WHERE p.id = ANY (@product_ids::bigint[]) AND p.active
  AND NOT EXISTS (SELECT 1 FROM site_items s WHERE s.product_id = p.id);

-- name: SetSiteSortMode :exec
UPDATE site_sync SET sort_mode = @sort_mode WHERE id = 1;
