-- Qualidade do lote: avaliação, prioridade, fotos e a fila de pedidos com falta.

-- name: HoldLot :execrows
UPDATE lots SET hold_reason = @reason, held_at = now(), held_by = sqlc.narg('by'), version = version + 1, updated_at = now()
WHERE id = @id AND hold_reason IS NULL;

-- name: ReleaseLot :execrows
UPDATE lots SET hold_reason = NULL, held_at = NULL, held_by = NULL, version = version + 1, updated_at = now()
WHERE id = @id AND hold_reason IS NOT NULL;

-- name: SetLotPriority :execrows
UPDATE lots SET priority_reason = sqlc.narg('reason'), priority_at = CASE WHEN sqlc.narg('reason')::text IS NULL THEN NULL ELSE now() END,
                version = version + 1, updated_at = now()
WHERE id = @id AND priority_reason IS DISTINCT FROM sqlc.narg('reason')::text;

-- name: CreateLotEvent :exec
INSERT INTO lot_events (lot_id, kind, notes, created_by) VALUES (@lot_id, @kind, sqlc.narg('notes'), sqlc.narg('created_by'));

-- name: ListLotEvents :many
SELECT e.id, e.kind, e.notes, e.created_at, u.name AS created_by_name
FROM lot_events e LEFT JOIN users u ON u.id = e.created_by
WHERE e.lot_id = @lot_id ORDER BY e.created_at, e.id;

-- name: CreateLotPhoto :one
INSERT INTO lot_photos (lot_id, content_type, size_bytes, data, caption, created_by)
VALUES (@lot_id, @content_type, @size_bytes, @data, sqlc.narg('caption'), sqlc.narg('created_by'))
RETURNING id;

-- name: ListLotPhotos :many
SELECT ph.id, ph.content_type, ph.size_bytes, ph.caption, ph.created_at, u.name AS created_by_name
FROM lot_photos ph LEFT JOIN users u ON u.id = ph.created_by
WHERE ph.lot_id = @lot_id ORDER BY ph.id;

-- name: GetLotPhoto :one
SELECT id, lot_id, content_type, data FROM lot_photos WHERE id = @id AND lot_id = @lot_id;

-- name: DeleteLotPhoto :execrows
DELETE FROM lot_photos WHERE id = @id AND lot_id = @lot_id;

-- name: ListHeldLots :many
-- Lotes em avaliação com saldo (a fila de quem avalia), os mais antigos primeiro.
SELECT l.id, l.product_id, l.balance, l.hold_reason, l.held_at, l.received_on, pr.name AS product_name, pr.variety AS product_variety,
       pr.grade AS product_grade, pr.stock_unit, sl.unit_id, un.name AS unit_name, sl.name AS location_name, hu.name AS held_by_name,
       (SELECT count(*) FROM lot_photos ph WHERE ph.lot_id = l.id)::int AS photos
FROM lots l
JOIN products pr ON pr.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
JOIN units un ON un.id = sl.unit_id
LEFT JOIN users hu ON hu.id = l.held_by
WHERE l.hold_reason IS NOT NULL AND l.balance > 0
  AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'))
ORDER BY l.held_at, l.id;

-- name: ListShortages :many
-- Pedidos confirmados (ainda não separados) que o saldo livre não cobre. O
-- saldo livre de cada produto, linha e box (sem os lotes em avaliação) vai
-- para os pedidos na ordem da entrega (data de entrega, depois a hora da
-- venda): o que passar do saldo é a falta daquele pedido.
WITH demand AS (
    SELECT s.id AS sale_id, s.unit_id, i.product_id, i.line, sum(i.stock_quantity)::numeric AS qty,
           coalesce(s.delivery_date, s.sold_at::date) AS need_on, s.sold_at
    FROM sales s JOIN sale_items i ON i.sale_id = s.id
    WHERE s.status = 'confirmed' AND i.stock_quantity > 0
    GROUP BY s.id, s.unit_id, i.product_id, i.line
), supply AS (
    SELECT sl.unit_id, l.product_id, l.line, sum(l.balance)::numeric AS free
    FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
    WHERE l.balance > 0 AND l.hold_reason IS NULL
    GROUP BY sl.unit_id, l.product_id, l.line
), queue AS (
    SELECT d.*, coalesce(su.free, 0) AS free,
           sum(d.qty) OVER (PARTITION BY d.unit_id, d.product_id, d.line
                            ORDER BY d.need_on, d.sold_at, d.sale_id) AS upto
    FROM demand d
    LEFT JOIN supply su ON su.unit_id = d.unit_id AND su.product_id = d.product_id AND su.line = d.line
)
SELECT q.sale_id, s.number AS sale_number, s.customer_id, s.delivery_date, s.sold_at, s.unit_id, un.name AS unit_name,
       s.shortage_ack_at, s.shortage_ack_note, au.name AS shortage_ack_by_name,
       coalesce(cp.trade_name, cp.legal_name, '') AS customer_name,
       q.product_id, q.line, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade, pr.stock_unit,
       q.qty::quantity_amount AS ordered,
       least(q.qty, q.upto - q.free)::quantity_amount AS short,
       q.free::quantity_amount AS free
FROM queue q
JOIN sales s ON s.id = q.sale_id
JOIN units un ON un.id = s.unit_id
JOIN products pr ON pr.id = q.product_id
LEFT JOIN parties cp ON cp.id = s.customer_id
LEFT JOIN users au ON au.id = s.shortage_ack_by
WHERE q.upto > q.free
  AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
  AND (sqlc.narg('sale_id')::bigint IS NULL OR s.id = sqlc.narg('sale_id'))
ORDER BY coalesce(s.delivery_date, s.sold_at::date), s.sold_at, s.id, lower(pr.name);

-- name: AckShortage :execrows
UPDATE sales SET shortage_ack_at = now(), shortage_ack_by = @by, shortage_ack_note = sqlc.narg('note'), updated_at = now()
WHERE id = @id AND status = 'confirmed';

-- name: ClearShortageAck :execrows
UPDATE sales SET shortage_ack_at = NULL, shortage_ack_by = NULL, shortage_ack_note = NULL, updated_at = now()
WHERE id = @id AND shortage_ack_at IS NOT NULL;
