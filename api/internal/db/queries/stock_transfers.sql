-- Transferências entre boxes ------------------------------------------------------

-- name: CreateStockTransfer :one
INSERT INTO stock_transfers (from_unit_id, to_unit_id, notes, created_by)
VALUES (@from_unit_id, @to_unit_id, sqlc.narg('notes'), sqlc.narg('created_by'))
RETURNING id;

-- name: CreateStockTransferItem :one
INSERT INTO stock_transfer_items (transfer_id, position, lot_id, quantity)
VALUES (@transfer_id, @position, @lot_id, @quantity)
RETURNING id;

-- name: GetStockTransfer :one
SELECT t.*, fu.name AS from_unit_name, tu.name AS to_unit_name,
       cu.name AS created_by_name, ru.name AS received_by_name, xu.name AS cancelled_by_name
FROM stock_transfers t
JOIN units fu ON fu.id = t.from_unit_id
JOIN units tu ON tu.id = t.to_unit_id
LEFT JOIN users cu ON cu.id = t.created_by
LEFT JOIN users ru ON ru.id = t.received_by
LEFT JOIN users xu ON xu.id = t.cancelled_by
WHERE t.id = @id;

-- name: LockStockTransfer :one
SELECT id, status, version, from_unit_id, to_unit_id FROM stock_transfers WHERE id = @id FOR UPDATE;

-- name: ListStockTransferItems :many
SELECT i.*, l.product_id, l.line, l.received_on, l.expires_on, pr.name AS product_name, pr.variety AS product_variety,
       pr.grade AS product_grade, pr.stock_unit, sl.name AS from_location_name, dl.name AS dest_location_name
FROM stock_transfer_items i
JOIN lots l ON l.id = i.lot_id
JOIN products pr ON pr.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
LEFT JOIN lots d ON d.id = i.dest_lot_id
LEFT JOIN stock_locations dl ON dl.id = d.location_id
WHERE i.transfer_id = @transfer_id
ORDER BY i.position;

-- name: ListStockTransfers :many
-- unit_id: as que saem OU chegam no box (vazio = todas).
SELECT t.id, t.from_unit_id, t.to_unit_id, t.status, t.notes, t.created_at, t.received_at, t.cancelled_at,
       fu.name AS from_unit_name, tu.name AS to_unit_name, cu.name AS created_by_name,
       (SELECT count(*) FROM stock_transfer_items i WHERE i.transfer_id = t.id)::int AS items,
       (SELECT string_agg(DISTINCT pr.name, ', ' ORDER BY pr.name) FROM stock_transfer_items i
          JOIN lots l ON l.id = i.lot_id JOIN products pr ON pr.id = l.product_id WHERE i.transfer_id = t.id)::text AS products
FROM stock_transfers t
JOIN units fu ON fu.id = t.from_unit_id
JOIN units tu ON tu.id = t.to_unit_id
LEFT JOIN users cu ON cu.id = t.created_by
WHERE (sqlc.narg('status')::text IS NULL OR t.status = sqlc.narg('status'))
  AND (sqlc.narg('unit_id')::bigint IS NULL OR t.from_unit_id = sqlc.narg('unit_id') OR t.to_unit_id = sqlc.narg('unit_id'))
ORDER BY t.created_at DESC, t.id DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: CountArrivingTransfers :one
-- Em trânsito para o box (o selo no menu).
SELECT count(*)::int FROM stock_transfers
WHERE status = 'in_transit' AND (sqlc.narg('unit_id')::bigint IS NULL OR to_unit_id = sqlc.narg('unit_id'));

-- name: CreateTransferredLot :one
-- O lote no destino: mesma entrada, produto, linha, dia de entrada, validade
-- e custo; o peso acompanha a proporção da quantidade.
INSERT INTO lots (entry_id, product_id, location_id, received_on, expires_on, quantity, balance, weight_kg, unit_cost,
                  line, transferred_from_lot_id)
SELECT src.entry_id, src.product_id, @location_id::bigint, src.received_on, src.expires_on,
       @quantity::quantity_amount, @quantity::quantity_amount,
       CASE WHEN src.weight_kg IS NULL THEN NULL ELSE round(src.weight_kg / src.quantity * @quantity::quantity_amount, 3) END,
       src.unit_cost, src.line, src.id
FROM lots src WHERE src.id = sqlc.arg('source_lot_id')::bigint
RETURNING lots.id;

-- name: SetStockTransferItemReceived :exec
UPDATE stock_transfer_items SET received_quantity = @received_quantity, dest_lot_id = sqlc.narg('dest_lot_id') WHERE id = @id;

-- name: SetStockTransferReceived :execrows
UPDATE stock_transfers
SET status = 'received', received_by = sqlc.narg('received_by'), received_at = now(), receive_notes = sqlc.narg('receive_notes'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'in_transit';

-- name: SetStockTransferCancelled :execrows
UPDATE stock_transfers
SET status = 'cancelled', cancelled_by = sqlc.narg('cancelled_by'), cancelled_at = now(), cancel_reason = @cancel_reason,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'in_transit';

-- name: AuditStockTransferNames :many
SELECT t.id, ('Transferência T' || t.id || ' · ' || fu.name || ' → ' || tu.name)::text AS name
FROM stock_transfers t JOIN units fu ON fu.id = t.from_unit_id JOIN units tu ON tu.id = t.to_unit_id
WHERE t.id = ANY (@ids::bigint[]);
