-- Pedidos do site (área do cliente, parte 3).

-- name: CreateWebOrder :one
INSERT INTO web_orders (customer_id, account_id, delivery_mode, desired_date, notes, customer_store_id)
VALUES (@customer_id, sqlc.narg('account_id'), @delivery_mode, @desired_date, sqlc.narg('notes'), sqlc.narg('customer_store_id'))
RETURNING id;

-- name: CreateWebOrderItem :exec
INSERT INTO web_order_items (order_id, position, product_id, line, unit_kind, packaging_id, unit_label, quantity, quoted_price)
VALUES (@order_id, @position, @product_id, @line, @unit_kind, sqlc.narg('packaging_id'), @unit_label, @quantity, sqlc.narg('quoted_price'));

-- name: GetWebOrder :one
SELECT o.*, coalesce(p.trade_name, p.legal_name)::text AS customer_name, a.name AS account_name, a.email AS account_email,
       s.number AS sale_number, u.name AS decided_by_name, cs.name AS store_name, cs.code AS store_code,
       coalesce((SELECT sum(i.amount - i.paid_amount) FROM sale_installments i JOIN sales s2 ON s2.id = i.sale_id
                 WHERE s2.customer_id = o.customer_id AND s2.status <> 'cancelled' AND i.paid_at IS NULL
                   AND i.due_date < @today::date), 0)::money_amount AS customer_overdue
FROM web_orders o
JOIN parties p ON p.id = o.customer_id
LEFT JOIN portal_accounts a ON a.id = o.account_id
LEFT JOIN sales s ON s.id = o.sale_id
LEFT JOIN users u ON u.id = o.decided_by
LEFT JOIN customer_stores cs ON cs.id = o.customer_store_id
WHERE o.id = @id;

-- name: LockWebOrder :one
SELECT id, customer_id, status FROM web_orders WHERE id = @id FOR UPDATE;

-- name: ListWebOrderItems :many
SELECT i.*, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade
FROM web_order_items i JOIN products pr ON pr.id = i.product_id
WHERE i.order_id = @order_id ORDER BY i.position;

-- Lista (box: todos; portal: só os do cliente).
-- name: ListWebOrders :many
SELECT o.id, o.customer_id, o.status, o.delivery_mode, o.desired_date, o.created_at, o.decided_at, o.sale_id,
       coalesce(p.trade_name, p.legal_name)::text AS customer_name, a.name AS account_name, s.number AS sale_number,
       o.customer_store_id, cs.name AS store_name, cs.code AS store_code,
       (SELECT count(*) FROM web_order_items i WHERE i.order_id = o.id)::int AS item_count,
       (SELECT count(*) FROM web_order_items i WHERE i.order_id = o.id AND i.quoted_price IS NULL)::int AS unpriced_count,
       coalesce((SELECT sum(round(i.quantity * i.quoted_price, 2)) FROM web_order_items i WHERE i.order_id = o.id), 0)::money_amount AS estimated_total,
       coalesce((SELECT sum(i.amount - i.paid_amount) FROM sale_installments i JOIN sales s2 ON s2.id = i.sale_id
                 WHERE s2.customer_id = o.customer_id AND s2.status <> 'cancelled' AND i.paid_at IS NULL
                   AND i.due_date < @today::date), 0)::money_amount AS customer_overdue
FROM web_orders o
JOIN parties p ON p.id = o.customer_id
LEFT JOIN portal_accounts a ON a.id = o.account_id
LEFT JOIN sales s ON s.id = o.sale_id
LEFT JOIN customer_stores cs ON cs.id = o.customer_store_id
WHERE (sqlc.narg('customer_id')::bigint IS NULL OR o.customer_id = sqlc.narg('customer_id'))
  AND (sqlc.narg('status')::text IS NULL OR o.status = sqlc.narg('status'))
ORDER BY (o.status = 'pending') DESC, o.created_at DESC
LIMIT @limit_rows;

-- name: CountPendingWebOrders :one
SELECT count(*) FROM web_orders WHERE status = 'pending';

-- name: AcceptWebOrder :exec
UPDATE web_orders SET status = 'accepted', sale_id = @sale_id, decided_at = now(), decided_by = sqlc.narg('decided_by'),
       version = version + 1, updated_at = now()
WHERE id = @id;

-- name: RejectWebOrder :execrows
UPDATE web_orders SET status = 'rejected', reject_reason = @reason, decided_at = now(), decided_by = sqlc.narg('decided_by'),
       version = version + 1, updated_at = now()
WHERE id = @id AND status = 'pending';

-- name: CancelWebOrder :execrows
UPDATE web_orders SET status = 'cancelled', version = version + 1, updated_at = now()
WHERE id = @id AND customer_id = @customer_id AND status = 'pending';

-- name: AuditWebOrderNames :many
SELECT o.id, ('Pedido do site nº ' || o.id || ' - ' || coalesce(p.trade_name, p.legal_name))::text AS name
FROM web_orders o JOIN parties p ON p.id = o.customer_id WHERE o.id = ANY (@ids::bigint[]);
