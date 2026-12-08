-- Controle de pallets (internal/pallet).

-- name: PalletBalances :many
-- Saldo por cliente/fornecedor (sem os cancelados). with_customer: pallets
-- nossos com o cliente; owed_supplier: pallets que devemos ao fornecedor.
SELECT m.party_id, coalesce(p.trade_name, p.legal_name)::text AS party_name,
       coalesce(sum(CASE m.kind WHEN 'lent' THEN m.quantity WHEN 'returned' THEN -m.quantity ELSE 0 END), 0)::int AS with_customer,
       coalesce(sum(CASE m.kind WHEN 'received' THEN m.quantity WHEN 'given_back' THEN -m.quantity ELSE 0 END), 0)::int AS owed_supplier,
       max(m.occurred_on)::date AS last_movement_on
FROM pallet_movements m
JOIN parties p ON p.id = m.party_id
WHERE m.cancelled_at IS NULL
  AND (sqlc.narg('party_id')::bigint IS NULL OR m.party_id = sqlc.narg('party_id'))
GROUP BY m.party_id, p.trade_name, p.legal_name
ORDER BY lower(coalesce(p.trade_name, p.legal_name));

-- name: ListPalletMovements :many
SELECT m.*, coalesce(p.trade_name, p.legal_name)::text AS party_name, s.number AS sale_number,
       u.name AS created_by_name, cu.name AS cancelled_by_name
FROM pallet_movements m
JOIN parties p ON p.id = m.party_id
LEFT JOIN sales s ON s.id = m.sale_id
LEFT JOIN users u ON u.id = m.created_by
LEFT JOIN users cu ON cu.id = m.cancelled_by
WHERE (sqlc.narg('party_id')::bigint IS NULL OR m.party_id = sqlc.narg('party_id'))
  AND (sqlc.narg('sale_id')::bigint IS NULL OR m.sale_id = sqlc.narg('sale_id'))
ORDER BY m.occurred_on DESC, m.id DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: GetPalletMovement :one
SELECT m.*, coalesce(p.trade_name, p.legal_name)::text AS party_name, s.number AS sale_number,
       u.name AS created_by_name, cu.name AS cancelled_by_name
FROM pallet_movements m
JOIN parties p ON p.id = m.party_id
LEFT JOIN sales s ON s.id = m.sale_id
LEFT JOIN users u ON u.id = m.created_by
LEFT JOIN users cu ON cu.id = m.cancelled_by
WHERE m.id = @id;

-- name: PalletPartyRoles :one
-- O cadastro é cliente? fornecedor?
SELECT EXISTS (SELECT 1 FROM customers c WHERE c.party_id = sqlc.arg('party_id')::bigint) AS is_customer,
       EXISTS (SELECT 1 FROM suppliers s WHERE s.party_id = sqlc.arg('party_id')::bigint) AS is_supplier;

-- name: GetSaleForPallets :one
SELECT customer_id, status, number FROM sales WHERE id = @id;

-- name: CreatePalletMovement :one
INSERT INTO pallet_movements (party_id, kind, quantity, occurred_on, sale_id, notes, created_by)
VALUES (@party_id, @kind, @quantity, @occurred_on, sqlc.narg('sale_id'), sqlc.narg('notes'), sqlc.narg('created_by'))
RETURNING id;

-- name: CancelPalletMovement :execrows
UPDATE pallet_movements SET cancelled_at = now(), cancelled_by = sqlc.narg('cancelled_by'), cancel_reason = @cancel_reason
WHERE id = @id AND cancelled_at IS NULL;
