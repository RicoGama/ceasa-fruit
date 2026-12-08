-- Preço do dia ----------------------------------------------------------------

-- name: ListPriceProducts :many
-- Produtos ativos para a grade do preço do dia.
SELECT p.id, p.name, p.variety, p.grade, p.category, p.stock_unit, p.nominal_weight_kg, p.sells_by_weight, p.select_eligible
FROM products p
WHERE p.active
  AND (sqlc.narg('search')::text IS NULL
       OR unaccent(p.name || ' ' || coalesce(p.variety, '') || ' ' || coalesce(p.grade, '') || ' ' || coalesce(p.code, ''))
          ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
ORDER BY lower(p.name), lower(coalesce(p.variety, '')), lower(coalesce(p.grade, ''));

-- name: ListPricePackagings :many
SELECT id, product_id, name, quantity FROM product_packagings
WHERE product_id = ANY (@product_ids::bigint[])
ORDER BY product_id, lower(name);

-- name: ListDailyPricesOn :many
-- Os preços publicados num dia (das duas linhas: convencional e Select).
SELECT d.product_id, d.line, d.unit_kind, d.packaging_id, d.price, d.updated_at, u.name AS updated_by_name
FROM daily_prices d
LEFT JOIN users u ON u.id = d.updated_by
WHERE d.price_date = @price_date;

-- name: ListLatestPricesBefore :many
-- O último preço de cada produto/forma antes do dia (o "de ontem", ou o
-- último que houve).
SELECT DISTINCT ON (d.product_id, d.line, d.unit_kind, coalesce(d.packaging_id, 0))
       d.product_id, d.line, d.unit_kind, d.packaging_id, d.price, d.price_date
FROM daily_prices d
WHERE d.price_date < @price_date
ORDER BY d.product_id, d.line, d.unit_kind, coalesce(d.packaging_id, 0), d.price_date DESC;

-- name: UpsertDailyPrice :exec
INSERT INTO daily_prices (price_date, product_id, line, unit_kind, packaging_id, price, updated_by)
VALUES (@price_date, @product_id, @line, @unit_kind, sqlc.narg('packaging_id'), @price, sqlc.narg('updated_by'))
ON CONFLICT (product_id, line, unit_kind, coalesce(packaging_id, 0), price_date)
DO UPDATE SET price = EXCLUDED.price, updated_by = EXCLUDED.updated_by, updated_at = now()
WHERE daily_prices.price IS DISTINCT FROM EXCLUDED.price;

-- name: DeleteDailyPrice :exec
DELETE FROM daily_prices
WHERE price_date = @price_date AND product_id = @product_id AND line = @line AND unit_kind = @unit_kind
  AND coalesce(packaging_id, 0) = coalesce(sqlc.narg('packaging_id')::bigint, 0);

-- name: ListEffectiveDailyPrices :many
-- O preço que vale num dia para cada forma de vender um produto: o do
-- próprio dia ou, se não houver, o do último dia que teve.
SELECT DISTINCT ON (d.unit_kind, coalesce(d.packaging_id, 0))
       d.unit_kind, d.packaging_id, d.price, d.price_date
FROM daily_prices d
WHERE d.product_id = @product_id AND d.line = @line AND d.price_date <= @price_date
ORDER BY d.unit_kind, coalesce(d.packaging_id, 0), d.price_date DESC;

-- Tabelas de preço --------------------------------------------------------------

-- name: ListPriceTables :many
SELECT t.*,
       (SELECT count(*) FROM price_table_items i WHERE i.price_table_id = t.id)::int AS items,
       (SELECT count(*) FROM customers c WHERE c.price_table_id = t.id)::int AS customers
FROM price_tables t
WHERE (sqlc.narg('active')::boolean IS NULL OR t.active = sqlc.narg('active'))
ORDER BY lower(t.name);

-- name: GetPriceTable :one
SELECT * FROM price_tables WHERE id = @id;

-- name: CreatePriceTable :one
INSERT INTO price_tables (name, adjustment_percent, notes, active)
VALUES (@name, @adjustment_percent, sqlc.narg('notes'), @active)
RETURNING id;

-- name: UpdatePriceTable :execrows
UPDATE price_tables
SET name = @name, adjustment_percent = @adjustment_percent, notes = sqlc.narg('notes'), active = @active,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: ListPriceTableItems :many
SELECT i.id, i.product_id, i.unit_kind, i.packaging_id, i.price,
       p.name AS product_name, p.variety AS product_variety, p.grade AS product_grade, p.stock_unit,
       pk.name AS packaging_name
FROM price_table_items i
JOIN products p ON p.id = i.product_id
LEFT JOIN product_packagings pk ON pk.id = i.packaging_id
WHERE i.price_table_id = @price_table_id
ORDER BY lower(p.name), i.unit_kind, pk.name;

-- name: DeletePriceTableItems :exec
DELETE FROM price_table_items WHERE price_table_id = @price_table_id;

-- name: CreatePriceTableItem :exec
INSERT INTO price_table_items (price_table_id, product_id, unit_kind, packaging_id, price)
VALUES (@price_table_id, @product_id, @unit_kind, sqlc.narg('packaging_id'), @price);

-- name: ListPriceTableProductItems :many
-- Os preços próprios da tabela para um produto.
SELECT unit_kind, packaging_id, price FROM price_table_items
WHERE price_table_id = @price_table_id AND product_id = @product_id;

-- name: AuditPriceTableNames :many
SELECT id, name FROM price_tables WHERE id = ANY (@ids::bigint[]);
