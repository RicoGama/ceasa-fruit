-- Painel do gestor. Datas no dia do Rio. "kg" = quantidade na unidade de
-- estoque × peso médio do produto (produto vendido por kg: 1). Produto sem
-- peso médio não entra nos totais em kg (entra nos valores em R$).

-- name: DashboardSales :one
SELECT count(*)::bigint AS count,
       coalesce(sum(s.total), 0)::money_amount AS total,
       count(DISTINCT s.customer_id)::bigint AS customers
FROM sales s
WHERE s.status <> 'cancelled'
  AND (s.sold_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
  AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'));

-- name: DashboardPurchases :one
-- Compras = entradas de fornecedor (não conta lote que veio de outro box nem
-- caixa classificada como Select, que já tinham entrado).
SELECT count(DISTINCT l.entry_id)::bigint AS entries,
       coalesce(sum(l.quantity * l.unit_cost), 0)::money_amount AS total,
       coalesce(sum(coalesce(l.weight_kg, l.quantity * CASE WHEN p.stock_unit = 'kg' THEN 1 ELSE p.nominal_weight_kg END)), 0)::quantity_amount AS kg
FROM lots l
JOIN products p ON p.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
WHERE l.entry_id IS NOT NULL AND l.parent_lot_id IS NULL AND l.transferred_from_lot_id IS NULL
  AND l.received_on BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
  AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'));

-- name: DashboardLosses :one
SELECT count(*)::bigint AS count,
       coalesce(sum(-m.quantity * coalesce(l.unit_cost, 0)), 0)::money_amount AS total,
       coalesce(sum(-m.quantity * CASE WHEN p.stock_unit = 'kg' THEN 1 ELSE p.nominal_weight_kg END), 0)::quantity_amount AS kg
FROM stock_movements m
JOIN lots l ON l.id = m.lot_id
JOIN products p ON p.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
WHERE m.kind = 'loss'
  AND (m.created_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
  AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'));

-- name: DashboardLossReasons :many
SELECT m.reason::text AS reason,
       coalesce(sum(-m.quantity * coalesce(l.unit_cost, 0)), 0)::money_amount AS total,
       count(*)::bigint AS count
FROM stock_movements m
JOIN lots l ON l.id = m.lot_id
JOIN stock_locations sl ON sl.id = l.location_id
WHERE m.kind = 'loss'
  AND (m.created_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
  AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'))
GROUP BY m.reason
ORDER BY 2 DESC;

-- name: DashboardQuotes :one
-- Caixa de pedidos (todo pedido que chega: e-mail, site, telefone...).
SELECT count(*) FILTER (WHERE status IN ('new', 'in_progress'))::bigint AS open,
       count(*) FILTER (WHERE status = 'new')::bigint AS waiting,
       count(*) FILTER (WHERE (received_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date)::bigint AS received,
       count(*) FILTER (WHERE status = 'converted'
                          AND (received_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date)::bigint AS converted,
       count(*) FILTER (WHERE status = 'discarded'
                          AND (updated_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date)::bigint AS discarded
FROM inbox_orders;

-- name: DashboardStock :one
-- Estoque agora: lotes com saldo, por idade (dias desde a entrada).
SELECT count(*)::bigint AS lots,
       coalesce(sum(l.balance * coalesce(l.unit_cost, 0)), 0)::money_amount AS value,
       coalesce(sum(l.balance * CASE WHEN p.stock_unit = 'kg' THEN 1 ELSE p.nominal_weight_kg END), 0)::quantity_amount AS kg,
       count(*) FILTER (WHERE sqlc.arg('today')::date - l.received_on <= 2)::bigint AS fresh,
       count(*) FILTER (WHERE sqlc.arg('today')::date - l.received_on BETWEEN 3 AND 5)::bigint AS middle,
       count(*) FILTER (WHERE sqlc.arg('today')::date - l.received_on > 5)::bigint AS old,
       count(*) FILTER (WHERE l.hold_reason IS NOT NULL)::bigint AS held,
       count(*) FILTER (WHERE l.priority_reason IS NOT NULL)::bigint AS priority,
       count(*) FILTER (WHERE l.expires_on IS NOT NULL AND l.expires_on <= sqlc.arg('today')::date + 2)::bigint AS expiring
FROM lots l
JOIN products p ON p.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
WHERE l.balance > 0
  AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'));

-- name: DashboardProducts :many
-- Por produto: vendas, compras e perdas no período e no anterior, e o
-- estoque de agora. As linhas que tiveram algum movimento.
WITH kgf AS (
    SELECT id, CASE WHEN stock_unit = 'kg' THEN 1 ELSE nominal_weight_kg END AS f FROM products
), sold AS (
    SELECT i.product_id,
           sum(i.total) FILTER (WHERE d BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date) AS value,
           sum(i.stock_quantity) FILTER (WHERE d BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date) AS qty,
           sum(i.stock_quantity) FILTER (WHERE d BETWEEN sqlc.arg('prev_from')::date AND sqlc.arg('prev_to')::date) AS qty_prev
    FROM sales s
    JOIN sale_items i ON i.sale_id = s.id
    CROSS JOIN LATERAL (SELECT (s.sold_at AT TIME ZONE 'America/Sao_Paulo')::date AS d) x
    WHERE s.status <> 'cancelled' AND d BETWEEN sqlc.arg('prev_from')::date AND sqlc.arg('to_day')::date
      AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
    GROUP BY i.product_id
), bought AS (
    SELECT l.product_id,
           sum(l.quantity * coalesce(l.unit_cost, 0)) FILTER (WHERE l.received_on BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date) AS value,
           sum(l.quantity) FILTER (WHERE l.received_on BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date) AS qty,
           sum(l.quantity) FILTER (WHERE l.received_on BETWEEN sqlc.arg('prev_from')::date AND sqlc.arg('prev_to')::date) AS qty_prev
    FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
    WHERE l.entry_id IS NOT NULL AND l.parent_lot_id IS NULL AND l.transferred_from_lot_id IS NULL
      AND l.received_on BETWEEN sqlc.arg('prev_from')::date AND sqlc.arg('to_day')::date
      AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'))
    GROUP BY l.product_id
), lost AS (
    SELECT l.product_id, sum(-m.quantity) AS qty, sum(-m.quantity * coalesce(l.unit_cost, 0)) AS value
    FROM stock_movements m JOIN lots l ON l.id = m.lot_id JOIN stock_locations sl ON sl.id = l.location_id
    WHERE m.kind = 'loss'
      AND (m.created_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
      AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'))
    GROUP BY l.product_id
), stocked AS (
    SELECT l.product_id, sum(l.balance) AS qty, count(*) AS lots
    FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
    WHERE l.balance > 0
      AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'))
    GROUP BY l.product_id
)
SELECT p.id AS product_id, p.name, p.variety, p.category, p.stock_unit,
       (k.f IS NOT NULL)::bool AS has_weight,
       coalesce(so.value, 0)::money_amount AS sales_value,
       coalesce(so.qty, 0)::quantity_amount AS sales_qty,
       coalesce(so.qty_prev, 0)::quantity_amount AS sales_qty_prev,
       coalesce(b.value, 0)::money_amount AS purchases_value,
       coalesce(b.qty, 0)::quantity_amount AS purchases_qty,
       coalesce(b.qty_prev, 0)::quantity_amount AS purchases_qty_prev,
       coalesce(lo.qty, 0)::quantity_amount AS losses_qty,
       coalesce(lo.value, 0)::money_amount AS losses_value,
       coalesce(st.qty, 0)::quantity_amount AS stock_qty,
       coalesce(st.lots, 0)::bigint AS stock_lots,
       coalesce(k.f, 0)::quantity_amount AS kg_per_unit
FROM products p
JOIN kgf k ON k.id = p.id
LEFT JOIN sold so ON so.product_id = p.id
LEFT JOIN bought b ON b.product_id = p.id
LEFT JOIN lost lo ON lo.product_id = p.id
LEFT JOIN stocked st ON st.product_id = p.id
WHERE so.product_id IS NOT NULL OR b.product_id IS NOT NULL OR lo.product_id IS NOT NULL OR st.product_id IS NOT NULL
ORDER BY coalesce(so.value, 0) DESC, lower(p.name);

-- name: DashboardSalesByDay :many
SELECT (s.sold_at AT TIME ZONE 'America/Sao_Paulo')::date AS day,
       count(*)::bigint AS count,
       coalesce(sum(s.total), 0)::money_amount AS total
FROM sales s
WHERE s.status <> 'cancelled'
  AND (s.sold_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
  AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
GROUP BY 1 ORDER BY 1;

-- name: DashboardTopCustomers :many
SELECT s.customer_id, coalesce(p.trade_name, p.legal_name, 'Consumidor') AS name,
       count(*)::bigint AS count, sum(s.total)::money_amount AS total
FROM sales s
LEFT JOIN parties p ON p.id = s.customer_id
WHERE s.status <> 'cancelled'
  AND (s.sold_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
  AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
GROUP BY s.customer_id, p.trade_name, p.legal_name
ORDER BY sum(s.total) DESC
LIMIT 5;

-- name: DashboardAttention :one
-- O que pede ação agora.
SELECT
  (SELECT count(*) FROM inbox_orders WHERE status = 'new')::bigint AS inbox_new,
  (SELECT count(*) FROM web_orders WHERE status = 'pending')::bigint AS web_pending,
  (SELECT count(*) FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
    WHERE l.balance > 0 AND l.hold_reason IS NOT NULL
      AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id')))::bigint AS lots_held,
  (SELECT count(*) FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
    WHERE l.balance > 0 AND l.expires_on IS NOT NULL AND l.expires_on <= sqlc.arg('today')::date + 2
      AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id')))::bigint AS lots_expiring,
  (SELECT count(*) FROM purchase_orders po
    WHERE NOT po.cancelled AND po.closed_at IS NULL AND po.expected_on < sqlc.arg('today')::date
      AND (sqlc.narg('unit_id')::bigint IS NULL OR po.unit_id = sqlc.narg('unit_id'))
      AND EXISTS (SELECT 1 FROM purchase_order_lines pl
                  WHERE pl.order_id = po.id
                    AND coalesce((SELECT sum(l.quantity) FROM lots l WHERE l.purchase_order_line_id = pl.id), 0) < pl.quantity)
  )::bigint AS purchases_late,
  (SELECT count(*) FROM stock_transfers t
    WHERE t.status = 'in_transit'
      AND (sqlc.narg('unit_id')::bigint IS NULL OR t.to_unit_id = sqlc.narg('unit_id')))::bigint AS transfers_arriving;

-- name: DashboardOpenInbox :many
SELECT o.id, o.source, o.status, o.received_at, o.subject,
       coalesce(p.trade_name, p.legal_name, o.sender_name, o.sender_email, o.sender_phone, 'Cliente não identificado') AS who,
       u.name AS assigned_name
FROM inbox_orders o
LEFT JOIN parties p ON p.id = o.customer_id
LEFT JOIN users u ON u.id = o.assigned_to
WHERE o.status IN ('new', 'in_progress')
ORDER BY o.received_at
LIMIT 6;

-- name: DashboardProposals :one
-- Propostas de preço: as versões mais novas de cada pedido, enviadas no período.
WITH last AS (
    SELECT DISTINCT ON (inbox_order_id) *
    FROM proposals
    WHERE (created_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
    ORDER BY inbox_order_id, version DESC
)
SELECT count(*)::bigint AS sent,
       count(*) FILTER (WHERE status = 'accepted')::bigint AS accepted,
       count(*) FILTER (WHERE status = 'lost')::bigint AS lost,
       count(*) FILTER (WHERE status = 'sent' AND valid_until >= sqlc.arg('today')::date)::bigint AS waiting,
       count(*) FILTER (WHERE status = 'sent' AND valid_until < sqlc.arg('today')::date)::bigint AS expired,
       coalesce(sum(total) FILTER (WHERE status = 'accepted'), 0)::money_amount AS accepted_value
FROM last;

-- name: DashboardProposalLossReasons :many
SELECT lost_reason::text AS reason, count(*)::bigint AS count
FROM proposals
WHERE status = 'lost'
  AND (decided_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN sqlc.arg('from_day')::date AND sqlc.arg('to_day')::date
GROUP BY lost_reason ORDER BY 2 DESC;
