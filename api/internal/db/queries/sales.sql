-- name: NextSaleNumber :one
-- Trava o contador até o fim da transação: números em ordem e sem buracos.
UPDATE sale_numbers SET last = last + 1 WHERE id = 1 RETURNING last;

-- name: CreateSale :one
INSERT INTO sales (unit_id, number, customer_id, channel, salesperson_id, status, delivery_mode, delivery_date,
                   payment_term_id, subtotal, discount, total, notes, created_by, delivered_at,
                   freight, freight_km, freight_price_per_km, freight_round_trip, freight_suggested, freight_from_unit_id)
VALUES (@unit_id, @number, sqlc.narg('customer_id'), @channel, sqlc.narg('salesperson_id'), @status, @delivery_mode,
        sqlc.narg('delivery_date'), sqlc.narg('payment_term_id'), @subtotal, @discount, @total, sqlc.narg('notes'),
        sqlc.narg('created_by'), CASE WHEN @status::text = 'delivered' THEN now() END,
        @freight, sqlc.narg('freight_km'), sqlc.narg('freight_price_per_km'), sqlc.narg('freight_round_trip'),
        sqlc.narg('freight_suggested'), sqlc.narg('freight_from_unit_id'))
RETURNING id;

-- name: UpdateSale :execrows
UPDATE sales
SET unit_id = @unit_id, customer_id = sqlc.narg('customer_id'), channel = @channel, salesperson_id = sqlc.narg('salesperson_id'),
    delivery_mode = @delivery_mode, delivery_date = sqlc.narg('delivery_date'),
    payment_term_id = sqlc.narg('payment_term_id'), subtotal = @subtotal, discount = @discount, total = @total,
    notes = sqlc.narg('notes'), freight = @freight, freight_km = sqlc.narg('freight_km'),
    freight_price_per_km = sqlc.narg('freight_price_per_km'), freight_round_trip = sqlc.narg('freight_round_trip'),
    freight_suggested = sqlc.narg('freight_suggested'), freight_from_unit_id = sqlc.narg('freight_from_unit_id'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'confirmed';

-- name: SetSaleStatus :execrows
UPDATE sales
SET status = @status,
    delivered_at = CASE WHEN @status::text = 'delivered' THEN now() ELSE delivered_at END,
    cancelled_at = CASE WHEN @status::text = 'cancelled' THEN now() ELSE cancelled_at END,
    cancel_reason = sqlc.narg('cancel_reason'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: GetSale :one
SELECT s.*, p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name, p.document AS customer_document,
       u.name AS salesperson_name, t.name AS payment_term_name, c.name AS created_by_name, un.name AS unit_name
FROM sales s
JOIN units un ON un.id = s.unit_id
LEFT JOIN parties p ON p.id = s.customer_id
LEFT JOIN users u ON u.id = s.salesperson_id
LEFT JOIN users c ON c.id = s.created_by
LEFT JOIN payment_terms t ON t.id = s.payment_term_id
WHERE s.id = @id;

-- name: ListSales :many
SELECT s.id, s.number, s.channel, s.status, s.delivery_mode, s.delivery_date, s.total, s.sold_at,
       s.customer_id, p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name,
       u.name AS salesperson_name, s.unit_id, un.name AS unit_name,
       (SELECT count(*) FROM sale_items i WHERE i.sale_id = s.id)::int AS items
FROM sales s
JOIN units un ON un.id = s.unit_id
LEFT JOIN parties p ON p.id = s.customer_id
LEFT JOIN users u ON u.id = s.salesperson_id
WHERE (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status'))
  AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
  AND (sqlc.narg('customer_id')::bigint IS NULL OR s.customer_id = sqlc.narg('customer_id'))
  AND (sqlc.narg('sold_from')::date IS NULL OR s.sold_at >= sqlc.narg('sold_from')::date)
  AND (sqlc.narg('sold_to')::date IS NULL OR s.sold_at < sqlc.narg('sold_to')::date + 1)
  AND (sqlc.narg('search')::text IS NULL
       OR s.number::text = sqlc.narg('search')
       OR unaccent(coalesce(p.trade_name, '') || ' ' || coalesce(p.legal_name, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
ORDER BY s.number DESC
LIMIT sqlc.arg('max_rows')::int OFFSET sqlc.arg('skip')::int;

-- name: CountSales :one
SELECT count(*), coalesce(sum(s.total) FILTER (WHERE s.status <> 'cancelled'), 0)::money_amount AS total
FROM sales s
LEFT JOIN parties p ON p.id = s.customer_id
WHERE (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status'))
  AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
  AND (sqlc.narg('customer_id')::bigint IS NULL OR s.customer_id = sqlc.narg('customer_id'))
  AND (sqlc.narg('sold_from')::date IS NULL OR s.sold_at >= sqlc.narg('sold_from')::date)
  AND (sqlc.narg('sold_to')::date IS NULL OR s.sold_at < sqlc.narg('sold_to')::date + 1)
  AND (sqlc.narg('search')::text IS NULL
       OR s.number::text = sqlc.narg('search')
       OR unaccent(coalesce(p.trade_name, '') || ' ' || coalesce(p.legal_name, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%');

-- name: ListSaleItems :many
SELECT i.*, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade
FROM sale_items i JOIN products pr ON pr.id = i.product_id
WHERE i.sale_id = @sale_id
ORDER BY i.position;

-- name: DeleteSaleItems :exec
DELETE FROM sale_items WHERE sale_id = @sale_id;

-- name: CreateSaleItem :exec
INSERT INTO sale_items (sale_id, position, product_id, line, unit_kind, packaging_id, unit_label, quantity,
                        stock_quantity, unit_price, gross, discount, total, list_price)
VALUES (@sale_id, @position, @product_id, @line, @unit_kind, sqlc.narg('packaging_id'), @unit_label, @quantity,
        sqlc.narg('stock_quantity'), @unit_price, @gross, @discount, @total, sqlc.narg('list_price'));

-- name: ListSaleInstallments :many
SELECT * FROM sale_installments WHERE sale_id = @sale_id ORDER BY number;

-- name: DeleteSaleInstallments :exec
DELETE FROM sale_installments WHERE sale_id = @sale_id;

-- name: CreateSaleInstallment :exec
INSERT INTO sale_installments (sale_id, number, due_date, amount, method)
VALUES (@sale_id, @number, @due_date, @amount, @method);

-- name: GetSaleProduct :one
-- O que a venda precisa saber do produto.
SELECT id, name, variety, grade, stock_unit, nominal_weight_kg, sells_by_weight, active, select_eligible
FROM products WHERE id = @id;

-- name: GetSalePackaging :one
SELECT id, product_id, name, quantity FROM product_packagings WHERE id = @id;

-- name: GetSaleCustomer :one
SELECT cu.party_id, cu.status, cu.default_payment_term_id, cu.price_table_id FROM customers cu WHERE cu.party_id = @id;

-- name: GetRoleMaxDiscount :one
SELECT key, max_discount_percent FROM roles WHERE id = @id;
