-- Área do cliente no site (VPS): o que o box envia e o que já foi enviado.

-- name: ListPortalSyncAccounts :many
-- Todas as contas (a VPS precisa saber também das desativadas, para tirar o
-- acesso), com "pode entrar" = conta e cliente ativos.
SELECT a.id, a.customer_id, a.name, a.email, (a.active AND c.status <> 'inactive')::boolean AS active
FROM portal_accounts a JOIN customers c ON c.party_id = a.customer_id
ORDER BY a.id;

-- name: ListPortalSyncTokens :many
-- Links de criar ou trocar a senha ainda válidos (vai só o hash).
SELECT token_hash, account_id, kind, expires_at FROM portal_password_tokens
WHERE used_at IS NULL AND expires_at > now()
ORDER BY account_id, created_at;

-- name: ListPortalSyncCustomers :many
-- Clientes com alguma conta ativa (os que têm dados na VPS).
SELECT DISTINCT a.customer_id FROM portal_accounts a JOIN customers c ON c.party_id = a.customer_id
WHERE a.active AND c.status <> 'inactive'
ORDER BY a.customer_id;

-- name: GetPortalSyncCustomer :one
SELECT p.id, p.legal_name, p.trade_name, p.document, p.email, p.phone, p.whatsapp, p.postal_code, p.street, p.number,
       p.complement, p.district, ci.name AS city_name, ci.state_code
FROM parties p LEFT JOIN cities ci ON ci.id = p.city_id
WHERE p.id = @id;

-- name: ListPortalSyncHashes :many
SELECT customer_id, hash FROM portal_sync_customers;

-- name: SavePortalSyncHash :exec
INSERT INTO portal_sync_customers (customer_id, hash) VALUES (@customer_id, @hash)
ON CONFLICT (customer_id) DO UPDATE SET hash = excluded.hash, pushed_at = now();

-- name: DeletePortalSyncHash :exec
DELETE FROM portal_sync_customers WHERE customer_id = @customer_id;

-- name: GetPortalSync :one
SELECT * FROM portal_sync;

-- name: SavePortalSyncAccounts :exec
UPDATE portal_sync SET accounts_hash = @accounts_hash;

-- name: SavePortalSyncSuccess :exec
UPDATE portal_sync SET last_success_at = now(), last_error = NULL;

-- name: SavePortalSyncError :exec
UPDATE portal_sync SET last_error = @error, last_error_at = now();

-- name: GetWebOrderByPortalQuote :one
SELECT id, customer_id, status FROM web_orders WHERE portal_quote_id = @portal_quote_id;

-- name: SetWebOrderPortalQuote :exec
-- A cotação já nasce com a situação que a VPS conhece (aguardando).
UPDATE web_orders SET portal_quote_id = @portal_quote_id, portal_pushed_status = 'pending' WHERE id = @id;

-- name: ListWebOrdersToPush :many
-- Cotações vindas da VPS cuja situação mudou no box e a VPS ainda não sabe.
SELECT o.id, o.portal_quote_id, o.status, o.reject_reason, o.sale_id, s.number AS sale_number, o.decided_at
FROM web_orders o LEFT JOIN sales s ON s.id = o.sale_id
WHERE o.portal_quote_id IS NOT NULL AND o.status IS DISTINCT FROM o.portal_pushed_status
ORDER BY o.id
LIMIT 200;

-- name: MarkWebOrderPushed :exec
UPDATE web_orders SET portal_pushed_status = @status WHERE id = @id;
