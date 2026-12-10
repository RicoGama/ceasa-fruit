-- Boxes (unidades) ------------------------------------------------------------------

-- name: ListUnits :many
-- O principal primeiro, depois pelo nome; com o número de locais e o que há
-- de estoque (lotes com saldo) em cada um.
SELECT u.*,
       (SELECT count(*) FROM stock_locations sl WHERE sl.unit_id = u.id AND sl.active)::int AS locations,
       (SELECT count(*) FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
         WHERE sl.unit_id = u.id AND l.balance > 0)::int AS lots
FROM units u
WHERE (sqlc.arg('include_inactive')::boolean OR u.active)
ORDER BY u.active DESC, u.is_main DESC, lower(u.name);

-- name: GetUnit :one
SELECT * FROM units WHERE id = @id;

-- name: GetMainUnit :one
SELECT * FROM units WHERE is_main;

-- name: CreateUnit :one
INSERT INTO units (name, notes) VALUES (@name, sqlc.narg('notes')) RETURNING *;

-- name: UpdateUnit :one
UPDATE units
SET name = @name, notes = sqlc.narg('notes'), is_main = @is_main, active = @active, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version
RETURNING *;

-- name: ClearMainUnit :exec
UPDATE units SET is_main = false, version = version + 1, updated_at = now() WHERE is_main AND id <> @keep_id;

-- name: LockUnits :exec
-- Uma alteração de box por vez (dois "principal" ao mesmo tempo não).
SELECT pg_advisory_xact_lock(hashtext('units'));

-- name: UnitBusy :one
-- O que impede desativar um box: lotes com saldo, vendas em andamento, caixa aberto.
SELECT (SELECT count(*) FROM lots l JOIN stock_locations sl ON sl.id = l.location_id
         WHERE sl.unit_id = @id AND l.balance > 0)::int AS lots,
       (SELECT count(*) FROM sales s WHERE s.unit_id = @id AND s.status IN ('confirmed', 'separated'))::int AS open_sales,
       (SELECT count(*) FROM cash_sessions cs JOIN cash_registers cr ON cr.id = cs.register_id
         WHERE cr.unit_id = @id AND cs.closed_at IS NULL)::int AS open_cash,
       (SELECT count(*) FROM stock_transfers t WHERE t.status = 'in_transit' AND (t.from_unit_id = @id OR t.to_unit_id = @id))::int AS open_transfers;

-- name: DeactivateUnitRegisters :exec
UPDATE cash_registers SET active = false, version = version + 1, updated_at = now() WHERE unit_id = @unit_id AND active;

-- name: DeactivateUnitLocations :exec
UPDATE stock_locations SET active = false, is_default = false, version = version + 1, updated_at = now()
WHERE unit_id = @unit_id AND active;

-- name: AuditUnitNames :many
SELECT id, name FROM units WHERE id = ANY (@ids::bigint[]);
