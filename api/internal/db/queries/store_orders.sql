-- Lojas do cliente ------------------------------------------------------------------------

-- name: ListCustomerStores :many
SELECT s.*, bp.trade_name AS billing_trade_name, bp.legal_name AS billing_legal_name, bp.document AS billing_document
FROM customer_stores s
LEFT JOIN parties bp ON bp.id = s.billing_customer_id
WHERE s.customer_id = @customer_id AND (sqlc.arg('include_inactive')::bool OR s.active)
ORDER BY s.position, s.id;

-- name: GetCustomerStore :one
SELECT * FROM customer_stores WHERE id = @id AND customer_id = @customer_id;

-- name: CreateCustomerStore :one
INSERT INTO customer_stores (customer_id, code, name, billing_customer_id, address, notes, position)
VALUES (@customer_id, @code, @name, sqlc.narg('billing_customer_id'), sqlc.narg('address'), sqlc.narg('notes'),
        coalesce((SELECT max(position) + 1 FROM customer_stores WHERE customer_id = @customer_id), 1))
RETURNING id;

-- name: UpdateCustomerStore :execrows
UPDATE customer_stores
SET code = @code, name = @name, billing_customer_id = sqlc.narg('billing_customer_id'), address = sqlc.narg('address'),
    notes = sqlc.narg('notes'), active = @active, version = version + 1, updated_at = now()
WHERE id = @id AND customer_id = @customer_id AND version = @version;

-- Produtos como o cliente chama ------------------------------------------------------------

-- name: ListCustomerProducts :many
SELECT cp.*, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade, pr.stock_unit
FROM customer_products cp
JOIN products pr ON pr.id = cp.product_id
WHERE cp.customer_id = @customer_id
ORDER BY lower(cp.customer_code);

-- name: UpsertCustomerProduct :one
INSERT INTO customer_products (customer_id, customer_code, customer_description, product_id, factor)
VALUES (@customer_id, @customer_code, sqlc.narg('customer_description'), @product_id, @factor)
ON CONFLICT (customer_id, lower(customer_code)) DO UPDATE
SET customer_description = coalesce(excluded.customer_description, customer_products.customer_description),
    product_id = excluded.product_id, factor = excluded.factor,
    version = customer_products.version + 1, updated_at = now()
RETURNING id;

-- name: DeleteCustomerProduct :execrows
DELETE FROM customer_products WHERE id = @id AND customer_id = @customer_id;

-- Mapas ------------------------------------------------------------------------------------

-- name: CreateStoreOrder :one
INSERT INTO store_orders (customer_id, unit_id, delivery_date, notes, source_file, inbox_order_id, created_by)
VALUES (@customer_id, @unit_id, @delivery_date, sqlc.narg('notes'), sqlc.narg('source_file'), sqlc.narg('inbox_order_id'),
        sqlc.narg('created_by'))
RETURNING id;

-- name: UpdateStoreOrder :execrows
UPDATE store_orders
SET unit_id = @unit_id, delivery_date = @delivery_date, notes = sqlc.narg('notes'), version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'draft';

-- name: DeleteStoreOrderLines :exec
DELETE FROM store_order_lines WHERE store_order_id = @store_order_id;

-- name: CreateStoreOrderLine :one
INSERT INTO store_order_lines (store_order_id, position, product_id, customer_code, customer_description, factor, unit_price)
VALUES (@store_order_id, @position, @product_id, sqlc.narg('customer_code'), sqlc.narg('customer_description'), @factor, @unit_price)
RETURNING id;

-- name: CreateStoreOrderCell :exec
INSERT INTO store_order_cells (line_id, store_id, quantity) VALUES (@line_id, @store_id, @quantity);

-- name: GetStoreOrder :one
SELECT o.*, coalesce(p.trade_name, p.legal_name)::text AS customer_name, u.name AS unit_name,
       cu.name AS created_by_name, fu.name AS confirmed_by_name
FROM store_orders o
JOIN parties p ON p.id = o.customer_id
JOIN units u ON u.id = o.unit_id
LEFT JOIN users cu ON cu.id = o.created_by
LEFT JOIN users fu ON fu.id = o.confirmed_by
WHERE o.id = @id;

-- name: LockStoreOrder :one
SELECT id, status, version, customer_id, unit_id, delivery_date, inbox_order_id FROM store_orders WHERE id = @id FOR UPDATE;

-- name: ListStoreOrderLines :many
SELECT l.*, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade, pr.stock_unit
FROM store_order_lines l
JOIN products pr ON pr.id = l.product_id
WHERE l.store_order_id = @store_order_id
ORDER BY l.position;

-- name: ListStoreOrderCells :many
SELECT c.line_id, c.store_id, c.quantity
FROM store_order_cells c
JOIN store_order_lines l ON l.id = c.line_id
WHERE l.store_order_id = @store_order_id;

-- name: ListStoreOrderStores :many
-- As lojas que aparecem no mapa: as que têm quantidade, na ordem do cliente.
SELECT DISTINCT s.id, s.code, s.name, s.position, s.billing_customer_id, s.address,
       bp.trade_name AS billing_trade_name, bp.legal_name AS billing_legal_name
FROM customer_stores s
JOIN store_order_cells c ON c.store_id = s.id
JOIN store_order_lines l ON l.id = c.line_id
LEFT JOIN parties bp ON bp.id = s.billing_customer_id
WHERE l.store_order_id = @store_order_id
ORDER BY s.position, s.id;

-- name: ListStoreOrders :many
SELECT o.id, o.customer_id, o.unit_id, o.status, o.delivery_date, o.source_file, o.created_at, o.confirmed_at,
       coalesce(p.trade_name, p.legal_name)::text AS customer_name, u.name AS unit_name,
       (SELECT count(*) FROM store_order_lines l WHERE l.store_order_id = o.id)::int AS lines,
       (SELECT count(DISTINCT c.store_id) FROM store_order_cells c JOIN store_order_lines l ON l.id = c.line_id
         WHERE l.store_order_id = o.id)::int AS stores,
       (SELECT coalesce(sum(round(c.quantity * l.unit_price, 2)), 0) FROM store_order_cells c
         JOIN store_order_lines l ON l.id = c.line_id WHERE l.store_order_id = o.id)::money_amount AS total
FROM store_orders o
JOIN parties p ON p.id = o.customer_id
JOIN units u ON u.id = o.unit_id
WHERE (sqlc.narg('status')::text IS NULL OR o.status = sqlc.narg('status'))
  AND (sqlc.narg('customer_id')::bigint IS NULL OR o.customer_id = sqlc.narg('customer_id'))
ORDER BY o.delivery_date DESC, o.id DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: ConfirmStoreOrder :exec
UPDATE store_orders SET status = 'confirmed', confirmed_by = sqlc.narg('confirmed_by'), confirmed_at = now(),
    version = version + 1, updated_at = now()
WHERE id = @id;

-- name: CancelStoreOrder :execrows
UPDATE store_orders SET status = 'cancelled', cancel_reason = @reason, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'draft';

-- name: SetSaleStoreOrder :exec
UPDATE sales SET store_order_id = @store_order_id, customer_store_id = @customer_store_id WHERE id = @id;

-- name: ListStoreOrderSales :many
SELECT s.id, s.number, s.status, s.total, s.customer_store_id, s.customer_id
FROM sales s WHERE s.store_order_id = @store_order_id
ORDER BY s.number;

-- name: SetInboxStoreOrder :exec
UPDATE inbox_orders
SET status = 'converted', store_order_id = @store_order_id, customer_id = coalesce(customer_id, @customer_id),
    assigned_to = coalesce(assigned_to, sqlc.narg('user_id')), assigned_at = coalesce(assigned_at, now()),
    version = version + 1, updated_at = now()
WHERE id = @id;

-- name: AuditStoreOrderNames :many
SELECT o.id, ('Mapa nº ' || o.id || ' · ' || coalesce(p.trade_name, p.legal_name))::text AS name
FROM store_orders o JOIN parties p ON p.id = o.customer_id
WHERE o.id = ANY (@ids::bigint[]);

-- name: ListProductsForMatch :many
SELECT id, name, variety, grade, stock_unit FROM products WHERE active ORDER BY name;

-- name: GetProductForMap :one
SELECT id, name, variety, grade, stock_unit, active FROM products WHERE id = @id;
