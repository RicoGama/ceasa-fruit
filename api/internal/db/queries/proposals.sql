-- name: NextProposalVersion :one
SELECT (coalesce(max(version), 0) + 1)::int FROM proposals WHERE inbox_order_id = @inbox_order_id;

-- name: SupersedeOpenProposal :exec
UPDATE proposals SET status = 'superseded', updated_at = now()
WHERE inbox_order_id = @inbox_order_id AND status = 'sent';

-- name: CreateProposal :one
INSERT INTO proposals (inbox_order_id, version, customer_id, recipient_name, recipient_email, valid_until,
                       delivery_mode, freight, payment_term_id, notes, subtotal, total, emailed_to, created_by)
VALUES (@inbox_order_id, @version, sqlc.narg('customer_id'), sqlc.narg('recipient_name'), sqlc.narg('recipient_email'),
        @valid_until, @delivery_mode, @freight, sqlc.narg('payment_term_id'), sqlc.narg('notes'), @subtotal, @total,
        sqlc.narg('emailed_to'), sqlc.narg('created_by'))
RETURNING id;

-- name: AddProposalItem :exec
INSERT INTO proposal_items (proposal_id, position, product_id, line, unit_kind, packaging_id, unit_label, quantity, unit_price, total)
VALUES (@proposal_id, @position, @product_id, @line, @unit_kind, sqlc.narg('packaging_id'), @unit_label, @quantity, @unit_price, @total);

-- name: ListProposals :many
SELECT p.*, u.name AS created_by_name, d.name AS decided_by_name, pt.name AS payment_term_name
FROM proposals p
LEFT JOIN users u ON u.id = p.created_by
LEFT JOIN users d ON d.id = p.decided_by
LEFT JOIN payment_terms pt ON pt.id = p.payment_term_id
WHERE p.inbox_order_id = @inbox_order_id
ORDER BY p.version DESC;

-- name: ListProposalItems :many
SELECT i.*, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade
FROM proposal_items i
JOIN proposals p ON p.id = i.proposal_id
JOIN products pr ON pr.id = i.product_id
WHERE p.inbox_order_id = @inbox_order_id
ORDER BY i.proposal_id, i.position;

-- name: LockProposal :one
SELECT * FROM proposals WHERE id = @id FOR UPDATE;

-- name: DecideProposal :execrows
UPDATE proposals
SET status = @status, lost_reason = sqlc.narg('lost_reason'), decision_note = sqlc.narg('decision_note'),
    decided_by = sqlc.narg('decided_by'), decided_at = now(), updated_at = now()
WHERE id = @id AND status = 'sent';

-- name: GetInboxRequested :one
SELECT requested FROM inbox_orders WHERE id = @id;

-- name: SetInboxRequested :exec
UPDATE inbox_orders SET requested = @requested WHERE id = @id;

-- name: CountInboxOpenProposalsExpired :one
SELECT count(*)::bigint FROM proposals WHERE status = 'sent' AND valid_until < @today::date;

-- name: AuditProposalNames :many
SELECT p.id, ('Proposta ' || p.inbox_order_id || '.' || p.version)::text AS name
FROM proposals p WHERE p.id = ANY (@ids::bigint[]);

-- name: AcceptOpenProposalOnSale :execrows
-- A venda foi lançada com a proposta ainda "enviada": ela conta como aceita.
UPDATE proposals
SET status = 'accepted', decision_note = 'Virou venda', decided_by = sqlc.narg('decided_by'), decided_at = now(), updated_at = now()
WHERE inbox_order_id = @inbox_order_id AND status = 'sent';

-- name: ListActiveProductNames :many
-- Para achar no cadastro os produtos citados no texto de um pedido.
SELECT id, name, variety, grade FROM products WHERE active;
