-- name: CreatePortalSignup :one
-- O mesmo pedido (site_id) não entra duas vezes: buscar de novo não duplica.
INSERT INTO portal_signups (site_id, person_type, document, legal_name, trade_name, contact_name, email, phone,
                            city, business_type, message, party_id, customer_id, requested_at)
VALUES (@site_id, @person_type, @document, @legal_name, sqlc.narg('trade_name'), @contact_name, @email,
        sqlc.narg('phone'), sqlc.narg('city'), sqlc.narg('business_type'), sqlc.narg('message'),
        sqlc.narg('party_id'), sqlc.narg('customer_id'), @requested_at)
ON CONFLICT (site_id) DO NOTHING
RETURNING id;

-- name: ListPortalSignups :many
SELECT s.*, p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name, u.name AS decided_by_name
FROM portal_signups s
LEFT JOIN parties p ON p.id = s.customer_id
LEFT JOIN users u ON u.id = s.decided_by
WHERE (sqlc.narg('status')::text IS NULL OR s.status = sqlc.narg('status')::text)
ORDER BY (s.status = 'pending') DESC, s.requested_at DESC
LIMIT 200;

-- name: GetPortalSignup :one
SELECT s.*, p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name, u.name AS decided_by_name
FROM portal_signups s
LEFT JOIN parties p ON p.id = s.customer_id
LEFT JOIN users u ON u.id = s.decided_by
WHERE s.id = @id;

-- name: LockPortalSignup :one
SELECT * FROM portal_signups WHERE id = @id FOR UPDATE;

-- name: CountPendingPortalSignups :one
SELECT count(*)::bigint FROM portal_signups WHERE status = 'pending';

-- name: ApprovePortalSignup :execrows
UPDATE portal_signups
SET status = 'approved', customer_id = @customer_id, account_id = @account_id,
    decided_by = sqlc.narg('decided_by'), decided_at = now(), version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'pending';

-- name: RejectPortalSignup :execrows
UPDATE portal_signups
SET status = 'rejected', reject_reason = @reject_reason,
    decided_by = sqlc.narg('decided_by'), decided_at = now(), version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND status = 'pending';

-- name: SignupEmailMatchesCustomer :one
-- O e-mail do pedido é o do cadastro do cliente (ou de um contato dele)?
SELECT EXISTS (
    SELECT 1 FROM parties p WHERE p.id = @customer_id AND lower(p.email) = lower(@email)
    UNION ALL
    SELECT 1 FROM party_contacts pc WHERE pc.party_id = @customer_id AND lower(pc.email) = lower(@email)
)::bool;

-- name: PortalAccountEmailTaken :one
SELECT EXISTS (SELECT 1 FROM portal_accounts WHERE email = lower(@email))::bool;

-- name: CountPortalSignupsByDocument :one
SELECT count(*)::bigint FROM portal_signups WHERE document = @document;

-- name: AuditPortalSignupNames :many
SELECT id, ('Pedido de acesso · ' || coalesce(trade_name, legal_name))::text AS name
FROM portal_signups WHERE id = ANY (@ids::bigint[]);
