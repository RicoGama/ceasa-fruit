-- Contas a receber ---------------------------------------------------------------

-- name: ListReceivables :many
-- Parcelas das vendas não canceladas. due_state: open (em aberto), overdue
-- (vencidas), paid (quitadas), vazio = todas.
SELECT i.id, i.sale_id, i.number, i.due_date, i.amount, i.paid_amount, i.method, i.paid_at,
       s.number AS sale_number, s.status AS sale_status, s.customer_id,
       p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name,
       (SELECT count(*) FROM sale_installments x WHERE x.sale_id = i.sale_id)::int AS installments
FROM sale_installments i
JOIN sales s ON s.id = i.sale_id
LEFT JOIN parties p ON p.id = s.customer_id
WHERE s.status <> 'cancelled'
  AND (sqlc.narg('due_state')::text IS NULL
       OR (sqlc.narg('due_state')::text = 'open' AND i.paid_at IS NULL)
       OR (sqlc.narg('due_state')::text = 'overdue' AND i.paid_at IS NULL AND i.due_date < @today::date)
       OR (sqlc.narg('due_state')::text = 'paid' AND i.paid_at IS NOT NULL))
  AND (sqlc.narg('customer_id')::bigint IS NULL OR s.customer_id = sqlc.narg('customer_id'))
  AND (sqlc.narg('due_from')::date IS NULL OR i.due_date >= sqlc.narg('due_from'))
  AND (sqlc.narg('due_to')::date IS NULL OR i.due_date <= sqlc.narg('due_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR s.number::text = sqlc.narg('search')
       OR unaccent(coalesce(p.trade_name, '') || ' ' || coalesce(p.legal_name, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
ORDER BY (i.paid_at IS NOT NULL), i.due_date, s.number, i.number
LIMIT sqlc.arg('max_rows')::int OFFSET sqlc.arg('skip')::int;

-- name: CountReceivables :one
SELECT count(*)
FROM sale_installments i
JOIN sales s ON s.id = i.sale_id
LEFT JOIN parties p ON p.id = s.customer_id
WHERE s.status <> 'cancelled'
  AND (sqlc.narg('due_state')::text IS NULL
       OR (sqlc.narg('due_state')::text = 'open' AND i.paid_at IS NULL)
       OR (sqlc.narg('due_state')::text = 'overdue' AND i.paid_at IS NULL AND i.due_date < @today::date)
       OR (sqlc.narg('due_state')::text = 'paid' AND i.paid_at IS NOT NULL))
  AND (sqlc.narg('customer_id')::bigint IS NULL OR s.customer_id = sqlc.narg('customer_id'))
  AND (sqlc.narg('due_from')::date IS NULL OR i.due_date >= sqlc.narg('due_from'))
  AND (sqlc.narg('due_to')::date IS NULL OR i.due_date <= sqlc.narg('due_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR s.number::text = sqlc.narg('search')
       OR unaccent(coalesce(p.trade_name, '') || ' ' || coalesce(p.legal_name, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%');

-- name: ReceivableTotals :one
-- O que falta receber: vencido, vence hoje, nos próximos 7 dias e o total.
SELECT coalesce(sum(i.amount - i.paid_amount) FILTER (WHERE i.due_date < @today::date), 0)::money_amount AS overdue,
       coalesce(sum(i.amount - i.paid_amount) FILTER (WHERE i.due_date = @today::date), 0)::money_amount AS due_today,
       coalesce(sum(i.amount - i.paid_amount) FILTER (WHERE i.due_date > @today::date AND i.due_date <= @week_end::date), 0)::money_amount AS next_7_days,
       coalesce(sum(i.amount - i.paid_amount), 0)::money_amount AS open_total
FROM sale_installments i
JOIN sales s ON s.id = i.sale_id
WHERE s.status <> 'cancelled' AND i.paid_at IS NULL;

-- name: GetInstallmentForUpdate :one
-- Trava a parcela: dois recebimentos ao mesmo tempo não passam do valor.
SELECT i.id, i.sale_id, i.number, i.due_date, i.amount, i.paid_amount, s.status AS sale_status, s.customer_id, s.number AS sale_number
FROM sale_installments i JOIN sales s ON s.id = i.sale_id
WHERE i.id = @id
FOR UPDATE OF i;

-- name: AddInstallmentPaid :exec
UPDATE sale_installments
SET paid_amount = paid_amount + @delta::money_amount,
    paid_at = CASE WHEN paid_amount + @delta::money_amount = amount THEN now() END
WHERE id = @id;

-- name: CreateReceipt :one
INSERT INTO receipts (sale_id, installment_id, amount, method, received_on, cash_session_id, check_id, notes, created_by)
VALUES (@sale_id, @installment_id, @amount, @method, @received_on, sqlc.narg('cash_session_id'), sqlc.narg('check_id'),
        sqlc.narg('notes'), sqlc.narg('created_by'))
RETURNING id;

-- name: GetReceiptForUpdate :one
SELECT r.*, c.status AS check_status, cs.closed_at AS session_closed_at, cs.user_id AS session_user_id
FROM receipts r
LEFT JOIN checks c ON c.id = r.check_id
LEFT JOIN cash_sessions cs ON cs.id = r.cash_session_id
WHERE r.id = @id
FOR UPDATE OF r;

-- name: ReverseReceipt :execrows
UPDATE receipts SET reversed_at = now(), reversed_by = sqlc.narg('reversed_by'), reverse_reason = @reverse_reason
WHERE id = @id AND reversed_at IS NULL;

-- name: ListSaleReceipts :many
SELECT r.id, r.installment_id, r.amount, r.method, r.received_on, r.check_id, r.notes, r.created_at,
       r.reversed_at, r.reverse_reason, r.cash_session_id,
       i.number AS installment_number, u.name AS created_by_name, ru.name AS reversed_by_name,
       c.number AS check_number, c.status AS check_status
FROM receipts r
JOIN sale_installments i ON i.id = r.installment_id
LEFT JOIN users u ON u.id = r.created_by
LEFT JOIN users ru ON ru.id = r.reversed_by
LEFT JOIN checks c ON c.id = r.check_id
WHERE r.sale_id = @sale_id
ORDER BY r.created_at, r.id;

-- name: CountSaleActiveReceipts :one
SELECT count(*) FROM receipts WHERE sale_id = @sale_id AND reversed_at IS NULL;

-- name: SumCheckActiveReceipts :one
-- Quanto do cheque já foi usado em recebimentos (um cheque pode pagar várias parcelas).
SELECT coalesce(sum(amount), 0)::money_amount FROM receipts WHERE check_id = @check_id AND reversed_at IS NULL;

-- name: ReverseCheckReceipts :many
-- Cheque devolvido: desfaz os recebimentos feitos com ele (a parcela reabre).
UPDATE receipts SET reversed_at = now(), reversed_by = sqlc.narg('reversed_by'), reverse_reason = @reverse_reason
WHERE check_id = @check_id AND reversed_at IS NULL
RETURNING installment_id, amount;

-- name: GetReceivedCheckForReceipt :one
SELECT id, direction, status, amount, party_id FROM checks WHERE id = @id FOR UPDATE;

-- Caixa do turno -----------------------------------------------------------------

-- name: GetOpenCashSession :one
SELECT * FROM cash_sessions WHERE user_id = @user_id AND closed_at IS NULL;

-- name: CreateCashSession :one
INSERT INTO cash_sessions (user_id, opening_amount, notes) VALUES (@user_id, @opening_amount, sqlc.narg('notes'))
RETURNING id;

-- name: GetCashSession :one
SELECT cs.*, u.name AS user_name FROM cash_sessions cs JOIN users u ON u.id = cs.user_id WHERE cs.id = @id;

-- name: CloseCashSession :execrows
UPDATE cash_sessions
SET closed_at = now(), expected_amount = @expected_amount, counted_amount = @counted_amount,
    notes = sqlc.narg('notes'), version = version + 1
WHERE id = @id AND version = @version AND closed_at IS NULL;

-- name: ListCashSessions :many
SELECT cs.*, u.name AS user_name FROM cash_sessions cs JOIN users u ON u.id = cs.user_id
WHERE (sqlc.narg('user_id')::bigint IS NULL OR cs.user_id = sqlc.narg('user_id'))
ORDER BY cs.closed_at IS NOT NULL, cs.opened_at DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: CashSessionReceiptTotals :many
-- Recebido no turno por forma de pagamento (sem os estornados).
SELECT method, count(*)::int AS quantity, sum(amount)::money_amount AS total
FROM receipts WHERE cash_session_id = @session_id AND reversed_at IS NULL
GROUP BY method ORDER BY method;

-- name: CashSessionMovementTotals :one
SELECT coalesce(sum(amount) FILTER (WHERE kind = 'supply'), 0)::money_amount AS supplies,
       coalesce(sum(amount) FILTER (WHERE kind = 'withdrawal'), 0)::money_amount AS withdrawals
FROM cash_movements WHERE session_id = @session_id;

-- name: CreateCashMovement :exec
INSERT INTO cash_movements (session_id, kind, amount, reason, created_by)
VALUES (@session_id, @kind, @amount, @reason, sqlc.narg('created_by'));

-- name: ListCashMovements :many
SELECT m.*, u.name AS created_by_name FROM cash_movements m LEFT JOIN users u ON u.id = m.created_by
WHERE m.session_id = @session_id ORDER BY m.created_at;

-- name: ListSessionReceipts :many
SELECT r.id, r.sale_id, r.amount, r.method, r.created_at, r.reversed_at, s.number AS sale_number,
       i.number AS installment_number, p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name
FROM receipts r
JOIN sales s ON s.id = r.sale_id
JOIN sale_installments i ON i.id = r.installment_id
LEFT JOIN parties p ON p.id = s.customer_id
WHERE r.cash_session_id = @session_id
ORDER BY r.created_at;

-- Crédito ----------------------------------------------------------------------

-- name: CustomerCredit :one
-- Limite, quanto o cliente deve (parcelas em aberto das vendas não
-- canceladas, menos a venda que está sendo alterada) e quanto está vencido.
SELECT cu.credit_limit,
       coalesce((SELECT sum(i.amount - i.paid_amount) FROM sale_installments i JOIN sales s ON s.id = i.sale_id
                 WHERE s.customer_id = cu.party_id AND s.status <> 'cancelled' AND i.paid_at IS NULL
                   AND s.id IS DISTINCT FROM sqlc.narg('exclude_sale_id')::bigint), 0)::money_amount AS open_balance,
       coalesce((SELECT sum(i.amount - i.paid_amount) FROM sale_installments i JOIN sales s ON s.id = i.sale_id
                 WHERE s.customer_id = cu.party_id AND s.status <> 'cancelled' AND i.paid_at IS NULL
                   AND i.due_date < @today::date), 0)::money_amount AS overdue
FROM customers cu WHERE cu.party_id = @customer_id;

-- name: SetSaleCreditOverride :exec
UPDATE sales SET credit_override_by = sqlc.narg('credit_override_by') WHERE id = @id;

-- name: AuditCashSessionNames :many
SELECT cs.id, ('Caixa de ' || u.name || ' · ' || to_char(cs.opened_at AT TIME ZONE 'America/Sao_Paulo', 'DD/MM/YYYY HH24:MI'))::text AS name
FROM cash_sessions cs JOIN users u ON u.id = cs.user_id WHERE cs.id = ANY (@ids::bigint[]);
