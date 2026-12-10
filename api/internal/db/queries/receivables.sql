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
INSERT INTO receipts (sale_id, installment_id, amount, late_fee, interest, method, received_on, cash_session_id, check_id, notes, created_by,
                      card_acquirer_id, card_modality, card_installments, card_fee_percent, card_fee, card_net, card_authorization)
VALUES (@sale_id, @installment_id, @amount, @late_fee, @interest, @method, @received_on, sqlc.narg('cash_session_id'), sqlc.narg('check_id'),
        sqlc.narg('notes'), sqlc.narg('created_by'),
        sqlc.narg('card_acquirer_id'), sqlc.narg('card_modality'), sqlc.narg('card_installments'), sqlc.narg('card_fee_percent'),
        sqlc.narg('card_fee'), sqlc.narg('card_net'), sqlc.narg('card_authorization'))
RETURNING id;

-- name: CreateCardSettlement :exec
INSERT INTO card_settlements (receipt_id, number, expected_on, amount) VALUES (@receipt_id, @number, @expected_on, @amount);

-- name: ListSaleCardSettlements :many
SELECT cs.receipt_id, cs.number, cs.expected_on, cs.amount
FROM card_settlements cs JOIN receipts r ON r.id = cs.receipt_id
WHERE r.sale_id = @sale_id
ORDER BY cs.receipt_id, cs.number;

-- name: CountActiveCardAcquirers :one
SELECT count(*)::int FROM card_acquirers WHERE active;

-- name: GetCardRateForReceipt :one
-- A maquininha (ativa) e a taxa da modalidade/parcelas, para o recebimento.
SELECT a.id, a.name, a.anticipate_installments, r.fee_percent, r.settlement_days
FROM card_acquirers a
JOIN card_fee_rates r ON r.acquirer_id = a.id AND r.modality = @modality AND r.installments = @installments
WHERE a.id = @acquirer_id AND a.active;

-- name: ListCardSettlements :many
-- Repasses previstos (de recebimentos não estornados) num período de data
-- prevista. status: pending (não caiu), overdue (não caiu e a data já
-- passou), settled (caiu), all.
SELECT cs.id, cs.receipt_id, cs.number, cs.expected_on, cs.amount,
       cs.settled_on, cs.settled_amount, cs.settled_at, cs.settle_notes, su.name AS settled_by_name,
       (r.amount + r.late_fee + r.interest)::money_amount AS receipt_amount, r.card_modality::text AS modality, r.card_installments::int AS installments,
       r.card_fee AS receipt_fee, r.received_on, r.card_authorization, s.id AS sale_id, s.number AS sale_number,
       a.id AS acquirer_id, a.name AS acquirer_name,
       coalesce(p.trade_name, p.legal_name, '')::text AS customer_name
FROM card_settlements cs
JOIN receipts r ON r.id = cs.receipt_id
JOIN sales s ON s.id = r.sale_id
JOIN card_acquirers a ON a.id = r.card_acquirer_id
LEFT JOIN parties p ON p.id = s.customer_id
LEFT JOIN users su ON su.id = cs.settled_by
WHERE r.reversed_at IS NULL
  AND cs.expected_on BETWEEN @date_from AND @date_to
  AND (sqlc.narg('acquirer_id')::bigint IS NULL OR a.id = sqlc.narg('acquirer_id'))
  AND CASE @status::text
        WHEN 'pending' THEN cs.settled_on IS NULL
        WHEN 'overdue' THEN cs.settled_on IS NULL AND cs.expected_on < @today
        WHEN 'settled' THEN cs.settled_on IS NOT NULL
        ELSE true END
ORDER BY cs.expected_on, a.name, s.number, cs.number;

-- name: CardSettlementTotals :one
-- Os números do topo da tela (todos os atrasados, independente do período).
SELECT coalesce(sum(cs.amount) FILTER (WHERE cs.settled_on IS NULL AND cs.expected_on < @today), 0)::money_amount AS overdue_total,
       count(*) FILTER (WHERE cs.settled_on IS NULL AND cs.expected_on < @today)::int AS overdue_count,
       coalesce(sum(cs.amount) FILTER (WHERE cs.settled_on IS NULL AND cs.expected_on >= @today), 0)::money_amount AS upcoming_total
FROM card_settlements cs
JOIN receipts r ON r.id = cs.receipt_id
WHERE r.reversed_at IS NULL
  AND (sqlc.narg('acquirer_id')::bigint IS NULL OR r.card_acquirer_id = sqlc.narg('acquirer_id'));

-- name: SettleCardSettlement :execrows
-- Marca que caiu (só se ainda não estava marcado e o recebimento vale).
UPDATE card_settlements cs
SET settled_on = @settled_on, settled_amount = coalesce(sqlc.narg('settled_amount')::money_amount, cs.amount),
    settled_by = sqlc.narg('settled_by'), settled_at = now(), settle_notes = sqlc.narg('settle_notes')
FROM receipts r
WHERE cs.id = @id AND r.id = cs.receipt_id AND r.reversed_at IS NULL AND cs.settled_on IS NULL;

-- name: UnsettleCardSettlements :execrows
UPDATE card_settlements
SET settled_on = NULL, settled_amount = NULL, settled_by = NULL, settled_at = NULL, settle_notes = NULL
WHERE id = ANY (@ids::bigint[]) AND settled_on IS NOT NULL;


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
SELECT r.id, r.installment_id, r.amount, r.late_fee, r.interest, r.method, r.received_on, r.check_id, r.notes, r.created_at,
       r.reversed_at, r.reverse_reason, r.cash_session_id,
       r.card_acquirer_id, r.card_modality, r.card_installments, r.card_fee_percent, r.card_fee, r.card_net, r.card_authorization,
       ca.name AS card_acquirer_name,
       i.number AS installment_number, u.name AS created_by_name, ru.name AS reversed_by_name,
       c.number AS check_number, c.status AS check_status
FROM receipts r
JOIN sale_installments i ON i.id = r.installment_id
LEFT JOIN users u ON u.id = r.created_by
LEFT JOIN users ru ON ru.id = r.reversed_by
LEFT JOIN checks c ON c.id = r.check_id
LEFT JOIN card_acquirers ca ON ca.id = r.card_acquirer_id
WHERE r.sale_id = @sale_id
ORDER BY r.created_at, r.id;

-- name: CountSaleActiveReceipts :one
SELECT count(*) FROM receipts WHERE sale_id = @sale_id AND reversed_at IS NULL;

-- name: SumCheckActiveReceipts :one
-- Quanto do cheque já foi usado em recebimentos (um cheque pode pagar várias parcelas).
SELECT coalesce(sum(amount + late_fee + interest), 0)::money_amount FROM receipts WHERE check_id = @check_id AND reversed_at IS NULL;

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
INSERT INTO cash_sessions (user_id, register_id, opening_amount, notes) VALUES (@user_id, sqlc.narg('register_id'), @opening_amount, sqlc.narg('notes'))
RETURNING id;

-- name: GetCashSession :one
SELECT cs.*, u.name AS user_name, cr.name AS register_name
FROM cash_sessions cs JOIN users u ON u.id = cs.user_id LEFT JOIN cash_registers cr ON cr.id = cs.register_id
WHERE cs.id = @id;

-- name: CloseCashSession :execrows
UPDATE cash_sessions
SET closed_at = now(), expected_amount = @expected_amount, counted_amount = @counted_amount,
    notes = sqlc.narg('notes'), version = version + 1
WHERE id = @id AND version = @version AND closed_at IS NULL;

-- name: ListCashSessions :many
SELECT cs.*, u.name AS user_name, cr.name AS register_name
FROM cash_sessions cs JOIN users u ON u.id = cs.user_id LEFT JOIN cash_registers cr ON cr.id = cs.register_id
WHERE (sqlc.narg('user_id')::bigint IS NULL OR cs.user_id = sqlc.narg('user_id'))
ORDER BY cs.closed_at IS NOT NULL, cs.opened_at DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: CashSessionReceiptTotals :many
-- Recebido no turno por forma de pagamento (sem os estornados), com multa e juros.
SELECT method, count(*)::int AS quantity, sum(amount + late_fee + interest)::money_amount AS total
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
SELECT r.id, r.sale_id, (r.amount + r.late_fee + r.interest)::money_amount AS amount, r.method, r.created_at, r.reversed_at, s.number AS sale_number,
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
-- canceladas, menos a venda que está sendo alterada) e quanto está vencido
-- (também sem essa venda).
SELECT cu.credit_limit,
       coalesce((SELECT sum(i.amount - i.paid_amount) FROM sale_installments i JOIN sales s ON s.id = i.sale_id
                 WHERE s.customer_id = cu.party_id AND s.status <> 'cancelled' AND i.paid_at IS NULL
                   AND s.id IS DISTINCT FROM sqlc.narg('exclude_sale_id')::bigint), 0)::money_amount AS open_balance,
       coalesce((SELECT sum(i.amount - i.paid_amount) FROM sale_installments i JOIN sales s ON s.id = i.sale_id
                 WHERE s.customer_id = cu.party_id AND s.status <> 'cancelled' AND i.paid_at IS NULL
                   AND s.id IS DISTINCT FROM sqlc.narg('exclude_sale_id')::bigint
                   AND i.due_date < @today::date), 0)::money_amount AS overdue
FROM customers cu WHERE cu.party_id = @customer_id;

-- name: SetSaleCreditOverride :exec
UPDATE sales SET credit_override_by = sqlc.narg('credit_override_by') WHERE id = @id;

-- name: AuditCashSessionNames :many
SELECT cs.id, ('Caixa de ' || u.name || coalesce(' · ' || cr.name, '') || ' · ' || to_char(cs.opened_at AT TIME ZONE 'America/Sao_Paulo', 'DD/MM/YYYY HH24:MI'))::text AS name
FROM cash_sessions cs JOIN users u ON u.id = cs.user_id LEFT JOIN cash_registers cr ON cr.id = cs.register_id
WHERE cs.id = ANY (@ids::bigint[]);

-- Multa e juros de atraso ---------------------------------------------------------

-- name: GetLateChargeRules :one
SELECT late_fee_percent, daily_interest FROM company WHERE id = 1;

-- name: UpdateLateChargeRules :execrows
UPDATE company SET late_fee_percent = @late_fee_percent, daily_interest = @daily_interest, version = version + 1, updated_at = now()
WHERE id = 1;

-- Balcões ------------------------------------------------------------------------

-- name: ListCashRegisters :many
-- Com quem está com o caixa aberto em cada um.
SELECT cr.*, cs.id AS open_session_id, u.name AS open_user_name, un.name AS unit_name
FROM cash_registers cr
JOIN units un ON un.id = cr.unit_id
LEFT JOIN cash_sessions cs ON cs.register_id = cr.id AND cs.closed_at IS NULL
LEFT JOIN users u ON u.id = cs.user_id
WHERE (NOT sqlc.arg('active_only')::boolean OR cr.active)
ORDER BY cr.active DESC, un.is_main DESC, lower(un.name), lower(cr.name);

-- name: GetCashRegister :one
SELECT * FROM cash_registers WHERE id = @id;

-- name: CountActiveCashRegisters :one
SELECT count(*) FROM cash_registers WHERE active;

-- name: CreateCashRegister :one
INSERT INTO cash_registers (unit_id, name) VALUES (@unit_id, @name) RETURNING id;

-- name: UpdateCashRegister :execrows
UPDATE cash_registers SET unit_id = @unit_id, name = @name, active = @active, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: AuditCashRegisterNames :many
SELECT id, name FROM cash_registers WHERE id = ANY (@ids::bigint[]);
