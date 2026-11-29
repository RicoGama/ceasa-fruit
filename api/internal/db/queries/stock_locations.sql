-- name: ListStockLocations :many
-- O padrão primeiro; depois box, câmaras, depósitos e outros, pelo nome.
SELECT * FROM stock_locations
WHERE (sqlc.arg('include_inactive')::boolean OR active)
ORDER BY active DESC, is_default DESC,
         array_position(ARRAY['box', 'cold_room', 'warehouse', 'other'], kind), lower(name);

-- name: GetStockLocation :one
SELECT * FROM stock_locations WHERE id = @id;

-- name: CreateStockLocation :one
INSERT INTO stock_locations (name, kind, min_temp, max_temp, is_default, notes)
VALUES (@name, @kind, sqlc.narg('min_temp'), sqlc.narg('max_temp'), @is_default, sqlc.narg('notes'))
RETURNING *;

-- name: UpdateStockLocation :one
UPDATE stock_locations
SET name = @name, kind = @kind, min_temp = sqlc.narg('min_temp'), max_temp = sqlc.narg('max_temp'),
    is_default = @is_default, notes = sqlc.narg('notes'), active = @active,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version
RETURNING *;

-- name: ClearDefaultStockLocation :exec
-- Antes de marcar outro como padrão (só pode haver um).
UPDATE stock_locations SET is_default = false, version = version + 1, updated_at = now()
WHERE is_default AND id <> @keep_id;

-- name: DeactivateStockLocation :execrows
UPDATE stock_locations SET active = false, version = version + 1, updated_at = now()
WHERE id = @id AND active AND NOT is_default;

-- name: LockStockLocations :exec
-- Uma alteração de local por vez (duas pessoas marcando padrões diferentes
-- ao mesmo tempo não podem acabar com dois padrões).
SELECT pg_advisory_xact_lock(hashtext('stock_locations'));
