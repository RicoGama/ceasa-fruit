-- Compras: pedidos aos fornecedores e a sugestão de reposição.

-- name: CreatePurchaseOrder :one
INSERT INTO purchase_orders (supplier_id, unit_id, expected_on, purchase_mode, consignment_commission, notes, created_by)
VALUES (@supplier_id, @unit_id, sqlc.narg('expected_on'), @purchase_mode, sqlc.narg('consignment_commission'), sqlc.narg('notes'), sqlc.narg('created_by'))
RETURNING id;

-- name: UpdatePurchaseOrder :execrows
UPDATE purchase_orders SET supplier_id = @supplier_id, unit_id = @unit_id, expected_on = sqlc.narg('expected_on'),
    purchase_mode = @purchase_mode, consignment_commission = sqlc.narg('consignment_commission'), notes = sqlc.narg('notes'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND closed_at IS NULL;

-- name: ClosePurchaseOrder :execrows
UPDATE purchase_orders SET closed_at = now(), closed_reason = @reason, cancelled = @cancelled, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND closed_at IS NULL;

-- name: ReopenPurchaseOrder :execrows
UPDATE purchase_orders SET closed_at = NULL, closed_reason = NULL, cancelled = false, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND closed_at IS NOT NULL AND NOT cancelled;

-- name: LockPurchaseOrder :one
SELECT id, supplier_id, unit_id, purchase_mode, consignment_commission, closed_at, cancelled, version
FROM purchase_orders WHERE id = @id FOR UPDATE;

-- name: DeletePurchaseOrderLines :exec
DELETE FROM purchase_order_lines WHERE order_id = @order_id;

-- name: CreatePurchaseOrderLine :exec
INSERT INTO purchase_order_lines (order_id, position, product_id, quantity, unit_cost, notes)
VALUES (@order_id, @position, @product_id, @quantity, sqlc.narg('unit_cost'), sqlc.narg('notes'));

-- name: GetPurchaseOrder :one
SELECT o.*, coalesce(p.trade_name, p.legal_name) AS supplier_name, un.name AS unit_name, u.name AS created_by_name,
       (SELECT count(*) FROM stock_entries e WHERE e.purchase_order_id = o.id)::int AS entries
FROM purchase_orders o
JOIN parties p ON p.id = o.supplier_id
JOIN units un ON un.id = o.unit_id
LEFT JOIN users u ON u.id = o.created_by
WHERE o.id = @id;

-- name: ListPurchaseOrderLines :many
-- As linhas com o que já chegou (a soma dos lotes ligados a cada uma).
SELECT pl.id, pl.position, pl.product_id, pl.quantity, pl.unit_cost, pl.notes,
       pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade, pr.stock_unit,
       coalesce((SELECT sum(l.quantity) FROM lots l WHERE l.purchase_order_line_id = pl.id), 0)::quantity_amount AS received
FROM purchase_order_lines pl
JOIN products pr ON pr.id = pl.product_id
WHERE pl.order_id = @order_id
ORDER BY pl.position;

-- name: ListPurchaseOrderEntries :many
SELECT e.id, e.received_on, e.document_number, e.created_at, u.name AS created_by_name,
       (SELECT count(*) FROM lots l WHERE l.entry_id = e.id)::int AS lots
FROM stock_entries e LEFT JOIN users u ON u.id = e.created_by
WHERE e.purchase_order_id = @order_id
ORDER BY e.received_on, e.id;

-- name: ListPurchaseOrders :many
-- status: open (nada chegou), partial, received, closed, cancelled; "pending"
-- = open + partial (o que ainda vai chegar); vazio = todos.
WITH lines AS (
    SELECT pl.order_id, count(*) AS n, sum(pl.quantity * coalesce(pl.unit_cost, 0)) AS total,
           bool_and(coalesce(r.received, 0) >= pl.quantity) AS all_in,
           bool_or(coalesce(r.received, 0) > 0) AS some_in,
           count(*) FILTER (WHERE coalesce(r.received, 0) < pl.quantity) AS pending_lines
    FROM purchase_order_lines pl
    LEFT JOIN LATERAL (SELECT sum(l.quantity) AS received FROM lots l WHERE l.purchase_order_line_id = pl.id) r ON true
    GROUP BY pl.order_id
), orders AS (
    SELECT o.*, coalesce(ln.n, 0)::int AS line_count, coalesce(ln.total, 0)::money_amount AS total,
           coalesce(ln.pending_lines, 0)::int AS pending_lines,
           CASE WHEN o.cancelled THEN 'cancelled'
                WHEN o.closed_at IS NOT NULL THEN 'closed'
                WHEN coalesce(ln.all_in, false) THEN 'received'
                WHEN coalesce(ln.some_in, false) THEN 'partial'
                ELSE 'open' END::text AS status
    FROM purchase_orders o LEFT JOIN lines ln ON ln.order_id = o.id
)
SELECT o.id, o.supplier_id, o.unit_id, o.expected_on, o.purchase_mode, o.created_at, o.line_count, o.total, o.pending_lines,
       o.status, coalesce(p.trade_name, p.legal_name) AS supplier_name, un.name AS unit_name
FROM orders o
JOIN parties p ON p.id = o.supplier_id
JOIN units un ON un.id = o.unit_id
WHERE (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status')::text = 'pending' AND o.status IN ('open', 'partial'))
       OR o.status = sqlc.narg('status')::text)
  AND (sqlc.narg('unit_id')::bigint IS NULL OR o.unit_id = sqlc.narg('unit_id'))
  AND (sqlc.narg('supplier_id')::bigint IS NULL OR o.supplier_id = sqlc.narg('supplier_id'))
ORDER BY (o.status IN ('open', 'partial')) DESC, o.expected_on NULLS LAST, o.id DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: GetPurchaseLineForEntry :one
-- A linha do pedido que a entrada diz receber (com o pedido, travado antes).
SELECT pl.id, pl.order_id, pl.product_id FROM purchase_order_lines pl WHERE pl.id = @id;

-- name: SetEntryPurchaseOrder :exec
UPDATE stock_entries SET purchase_order_id = @purchase_order_id WHERE id = @id;

-- name: SetLotPurchaseLine :exec
UPDATE lots SET purchase_order_line_id = @line_id WHERE id = @id;

-- name: Replenishment :many
-- Por produto ativo no box: o que saiu nos últimos dias (vendas menos
-- devoluções), o saldo livre (sem lote em avaliação), o que está em pedidos
-- de venda confirmados e o que já foi pedido aos fornecedores e não chegou.
-- O fornecedor sugerido é o preferido no cadastro, senão o da última entrada.
WITH sold AS (
    SELECT l.product_id, -sum(m.quantity)::numeric AS qty
    FROM stock_movements m
    JOIN lots l ON l.id = m.lot_id
    JOIN stock_locations sl ON sl.id = l.location_id
    WHERE m.kind IN ('sale', 'sale_return') AND l.line = 'conventional'
      AND m.created_at >= now() - make_interval(days => sqlc.arg('lookback_days')::int)
      AND sl.unit_id = @unit_id
    GROUP BY l.product_id
), free AS (
    SELECT l.product_id, sum(l.balance)::numeric AS qty
    FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
    WHERE l.balance > 0 AND l.hold_reason IS NULL AND l.line = 'conventional' AND sl.unit_id = @unit_id
    GROUP BY l.product_id
), reserved AS (
    SELECT i.product_id, sum(i.stock_quantity)::numeric AS qty
    FROM sale_items i JOIN sales s ON s.id = i.sale_id
    WHERE s.status = 'confirmed' AND i.line = 'conventional' AND s.unit_id = @unit_id AND i.stock_quantity > 0
    GROUP BY i.product_id
), ordered AS (
    SELECT pl.product_id, sum(greatest(pl.quantity - coalesce(r.received, 0), 0))::numeric AS qty
    FROM purchase_order_lines pl
    JOIN purchase_orders o ON o.id = pl.order_id
    LEFT JOIN LATERAL (SELECT sum(l.quantity) AS received FROM lots l WHERE l.purchase_order_line_id = pl.id) r ON true
    WHERE o.closed_at IS NULL AND o.unit_id = @unit_id
    GROUP BY pl.product_id
)
SELECT pr.id, pr.name, pr.variety, pr.grade, pr.stock_unit,
       coalesce(sold.qty, 0)::quantity_amount AS sold,
       coalesce(free.qty, 0)::quantity_amount AS free,
       coalesce(reserved.qty, 0)::quantity_amount AS reserved,
       coalesce(ordered.qty, 0)::quantity_amount AS ordered,
       coalesce(sup.supplier_id, 0)::bigint AS supplier_id, coalesce(sup.supplier_name, '')::text AS supplier_name
FROM products pr
LEFT JOIN sold ON sold.product_id = pr.id
LEFT JOIN free ON free.product_id = pr.id
LEFT JOIN reserved ON reserved.product_id = pr.id
LEFT JOIN ordered ON ordered.product_id = pr.id
LEFT JOIN LATERAL (
    SELECT x.supplier_id, coalesce(p.trade_name, p.legal_name) AS supplier_name
    FROM (
        (SELECT sp.supplier_id, 0 AS rank, now() AS at FROM supplier_products sp
         JOIN suppliers su ON su.party_id = sp.supplier_id AND su.status = 'active'
         WHERE sp.product_id = pr.id AND sp.preferred LIMIT 1)
        UNION ALL
        (SELECT e.supplier_id, 1, e.created_at FROM lots l JOIN stock_entries e ON e.id = l.entry_id
         WHERE l.product_id = pr.id ORDER BY e.created_at DESC LIMIT 1)
    ) x JOIN parties p ON p.id = x.supplier_id
    ORDER BY x.rank, x.at DESC LIMIT 1
) sup ON true
WHERE pr.active AND (sold.qty > 0 OR reserved.qty > 0)
ORDER BY lower(pr.name);

-- name: AuditPurchaseOrderNames :many
SELECT o.id, ('Pedido de compra PC' || o.id || ' · ' || coalesce(p.trade_name, p.legal_name))::text AS name
FROM purchase_orders o JOIN parties p ON p.id = o.supplier_id WHERE o.id = ANY (@ids::bigint[]);
