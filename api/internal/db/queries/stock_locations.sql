-- name: ListStockLocations :many
-- O padrão primeiro; depois box, câmaras, depósitos e outros, pelo nome.
SELECT * FROM stock_locations
WHERE (sqlc.arg('include_inactive')::boolean OR active)
  AND (sqlc.narg('unit_id')::bigint IS NULL OR unit_id = sqlc.narg('unit_id'))
ORDER BY active DESC, unit_id, is_default DESC,
         array_position(ARRAY['box', 'cold_room', 'warehouse', 'other'], kind), lower(name);

-- name: GetStockLocation :one
SELECT * FROM stock_locations WHERE id = @id;

-- name: CreateStockLocation :one
INSERT INTO stock_locations (unit_id, name, kind, min_temp, max_temp, is_default, notes)
VALUES (@unit_id, @name, @kind, sqlc.narg('min_temp'), sqlc.narg('max_temp'), @is_default, sqlc.narg('notes'))
RETURNING *;

-- name: UpdateStockLocation :one
UPDATE stock_locations
SET unit_id = @unit_id, name = @name, kind = @kind, min_temp = sqlc.narg('min_temp'), max_temp = sqlc.narg('max_temp'),
    is_default = @is_default, notes = sqlc.narg('notes'), active = @active,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version
RETURNING *;

-- name: ClearDefaultStockLocation :exec
-- Antes de marcar outro como padrão (um por box).
UPDATE stock_locations SET is_default = false, version = version + 1, updated_at = now()
WHERE is_default AND unit_id = @unit_id AND id <> @keep_id;

-- name: DeactivateStockLocation :execrows
UPDATE stock_locations SET active = false, version = version + 1, updated_at = now()
WHERE id = @id AND active AND NOT is_default;

-- name: LockStockLocations :exec
-- Uma alteração de local por vez (duas pessoas marcando padrões diferentes
-- ao mesmo tempo não podem acabar com dois padrões).
SELECT pg_advisory_xact_lock(hashtext('stock_locations'));

-- name: GetDefaultStockLocation :one
-- O local padrão do box (para onde vai a mercadoria quando ninguém escolhe).
SELECT * FROM stock_locations WHERE unit_id = @unit_id AND is_default;

-- name: LocationHasStock :one
SELECT EXISTS (SELECT 1 FROM lots WHERE location_id = @location_id AND balance > 0);
