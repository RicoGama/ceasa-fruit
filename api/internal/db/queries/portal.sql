-- Área do cliente (portal): contas, sessões, links de senha e cadastro.

-- Contas (tela do cliente, lado do box) ---------------------------------------------

-- name: ListPortalAccounts :many
SELECT a.*, u.name AS invited_by_name,
       -- sem convite pendente = '0001-01-01' (o sqlc não sabe que max() pode ser nulo)
       coalesce((SELECT max(t.expires_at) FROM portal_password_tokens t
                 WHERE t.account_id = a.id AND t.kind = 'invite' AND t.used_at IS NULL), '0001-01-01')::timestamptz AS invite_expires_at
FROM portal_accounts a LEFT JOIN users u ON u.id = a.invited_by
WHERE a.customer_id = @customer_id ORDER BY lower(a.name), a.id;

-- name: GetPortalAccount :one
SELECT * FROM portal_accounts WHERE id = @id;

-- name: CreatePortalAccount :one
INSERT INTO portal_accounts (customer_id, name, email, invited_by)
VALUES (@customer_id, @name, @email, sqlc.narg('invited_by'))
RETURNING *;

-- name: UpdatePortalAccount :execrows
UPDATE portal_accounts SET name = @name, email = @email, active = @active, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: MarkPortalInvited :exec
UPDATE portal_accounts SET invited_at = now(), invited_by = sqlc.narg('invited_by') WHERE id = @id;

-- name: CountActivePortalCustomer :one
-- O cliente existe e não está inativo (bloqueado por crédito ainda entra).
SELECT count(*) FROM customers WHERE party_id = @customer_id AND status <> 'inactive';

-- Links de senha ------------------------------------------------------------------

-- name: CreatePortalPasswordToken :exec
INSERT INTO portal_password_tokens (token_hash, account_id, kind, expires_at)
VALUES (@token_hash, @account_id, @kind, @expires_at);

-- name: InvalidatePortalPasswordTokens :exec
UPDATE portal_password_tokens SET used_at = now() WHERE account_id = @account_id AND used_at IS NULL;

-- Uso único: marca como usado e devolve a conta. Vencido ou já usado: nada.
-- name: ConsumePortalPasswordToken :one
UPDATE portal_password_tokens t SET used_at = now()
FROM portal_accounts a
WHERE t.token_hash = @token_hash AND t.used_at IS NULL AND t.expires_at > now()
  AND a.id = t.account_id AND a.active
RETURNING t.account_id, t.kind;

-- name: SetPortalPassword :exec
UPDATE portal_accounts SET password_hash = @password_hash, updated_at = now() WHERE id = @id;

-- Login e sessões -----------------------------------------------------------------

-- name: GetPortalAccountByEmail :one
SELECT a.*, (c.status <> 'inactive')::bool AS customer_active
FROM portal_accounts a JOIN customers c ON c.party_id = a.customer_id
WHERE a.email = @email;

-- name: TouchPortalLogin :exec
UPDATE portal_accounts SET last_login_at = now() WHERE id = @id;

-- name: CreatePortalSessionLog :one
INSERT INTO access_log (kind, area, portal_account_id, email, ip, user_agent)
VALUES ('session', 'portal', @portal_account_id, @email, @ip, @user_agent)
RETURNING id;

-- name: CreatePortalFailedLoginLog :exec
INSERT INTO access_log (kind, area, portal_account_id, email, ip, user_agent, ended_at, end_reason)
VALUES ('failed_login', 'portal', sqlc.narg('portal_account_id'), @email, @ip, @user_agent, now(), @reason);

-- name: CreatePortalSession :exec
INSERT INTO portal_sessions (token_hash, account_id, expires_at, access_log_id)
VALUES (@token_hash, @account_id, @expires_at, @access_log_id);

-- A sessão só vale com a conta ativa, com senha criada e o cliente não inativo.
-- name: GetPortalSession :one
SELECT a.id AS account_id, a.name AS account_name, a.email AS account_email, a.customer_id,
       p.legal_name AS customer_name, p.trade_name AS customer_trade_name,
       s.access_log_id, l.last_seen_at
FROM portal_sessions s
JOIN portal_accounts a ON a.id = s.account_id
JOIN customers c ON c.party_id = a.customer_id
JOIN parties p ON p.id = a.customer_id
LEFT JOIN access_log l ON l.id = s.access_log_id
WHERE s.token_hash = @token_hash AND s.expires_at > now()
  AND a.active AND a.password_hash IS NOT NULL AND c.status <> 'inactive';

-- name: EndPortalSession :exec
WITH ended AS (
    DELETE FROM portal_sessions s WHERE s.token_hash = @token_hash RETURNING s.access_log_id
)
UPDATE access_log SET ended_at = now(), end_reason = @reason
WHERE id IN (SELECT access_log_id FROM ended) AND ended_at IS NULL;

-- name: EndPortalAccountSessions :exec
WITH ended AS (
    DELETE FROM portal_sessions s WHERE s.account_id = @account_id RETURNING s.access_log_id
)
UPDATE access_log SET ended_at = now(), end_reason = @reason
WHERE id IN (SELECT access_log_id FROM ended) AND ended_at IS NULL;

-- Meus dados ----------------------------------------------------------------------

-- name: GetPortalProfile :one
SELECT p.id, p.person_type, p.document, p.legal_name, p.trade_name, p.state_registration,
       p.email, p.phone, p.whatsapp, p.postal_code, p.street, p.number, p.complement, p.district,
       p.city_id, ci.name AS city_name, ci.state_code, p.version
FROM parties p LEFT JOIN cities ci ON ci.id = p.city_id
WHERE p.id = @id;

-- Só os campos de contato e endereço: documento, razão social e IE ficam com o box.
-- name: UpdatePortalProfile :execrows
UPDATE parties
SET email = sqlc.narg('email'), phone = sqlc.narg('phone'), whatsapp = sqlc.narg('whatsapp'),
    postal_code = sqlc.narg('postal_code'), street = sqlc.narg('street'), number = sqlc.narg('number'),
    complement = sqlc.narg('complement'), district = sqlc.narg('district'), city_id = sqlc.narg('city_id'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: AuditPortalAccountNames :many
SELECT a.id, (a.name || ' (área do cliente)')::text AS name FROM portal_accounts a WHERE a.id = ANY (@ids::bigint[]);

-- Minhas compras (sempre do cliente da conta logada) ------------------------------

-- name: ListPortalPurchases :many
SELECT s.id, s.number, s.status, s.channel, s.delivery_mode, s.delivery_date, s.sold_at, s.total,
       (SELECT count(*) FROM sale_items i WHERE i.sale_id = s.id)::int AS item_count,
       CASE WHEN s.status = 'cancelled' THEN 0
            ELSE coalesce((SELECT sum(si.amount - si.paid_amount) FROM sale_installments si WHERE si.sale_id = s.id), 0)
       END::money_amount AS open_amount,
       coalesce((SELECT min(si.due_date) FROM sale_installments si
                 WHERE si.sale_id = s.id AND si.paid_at IS NULL AND s.status <> 'cancelled'), '0001-01-01')::date AS next_due
FROM sales s
WHERE s.customer_id = @customer_id
  AND (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status'))
ORDER BY s.sold_at DESC, s.id DESC
LIMIT @limit_rows OFFSET @offset_rows;

-- name: CountPortalPurchases :one
SELECT count(*) FROM sales s
WHERE s.customer_id = @customer_id
  AND (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status'));

-- O que falta pagar e quanto já venceu (vendas não canceladas).
-- name: PortalOpenTotals :one
SELECT coalesce(sum(si.amount - si.paid_amount), 0)::money_amount AS open_total,
       coalesce(sum(si.amount - si.paid_amount) FILTER (WHERE si.due_date < @today::date), 0)::money_amount AS overdue_total
FROM sale_installments si JOIN sales s ON s.id = si.sale_id
WHERE s.customer_id = @customer_id AND s.status <> 'cancelled' AND si.paid_at IS NULL;

-- name: GetPortalPurchase :one
SELECT s.id, s.number, s.status, s.channel, s.delivery_mode, s.delivery_date, s.sold_at, s.subtotal, s.discount, s.total,
       s.delivered_at, s.cancelled_at, pt.name AS payment_term_name
FROM sales s LEFT JOIN payment_terms pt ON pt.id = s.payment_term_id
WHERE s.id = @id AND s.customer_id = @customer_id;

-- name: GetPortalPriceTableID :one
SELECT price_table_id FROM customers WHERE party_id = @customer_id;
