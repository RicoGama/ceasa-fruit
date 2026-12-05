-- Maquininhas de cartão e taxas.

-- name: ListCardAcquirers :many
SELECT * FROM card_acquirers
WHERE (@include_inactive::boolean OR active)
ORDER BY active DESC, lower(name);

-- name: GetCardAcquirer :one
SELECT * FROM card_acquirers WHERE id = @id;

-- name: ListCardFeeRates :many
SELECT * FROM card_fee_rates WHERE acquirer_id = ANY (@acquirer_ids::bigint[])
ORDER BY acquirer_id, CASE modality WHEN 'debit' THEN 1 WHEN 'credit' THEN 2 ELSE 3 END, installments;

-- name: CreateCardAcquirer :one
INSERT INTO card_acquirers (name, anticipate_installments, bank_account_id, active, notes)
VALUES (@name, @anticipate_installments, sqlc.narg('bank_account_id'), @active, sqlc.narg('notes'))
RETURNING id;

-- name: UpdateCardAcquirer :execrows
UPDATE card_acquirers
SET name = @name, anticipate_installments = @anticipate_installments, bank_account_id = sqlc.narg('bank_account_id'),
    active = @active, notes = sqlc.narg('notes'), version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: DeleteCardFeeRatesExcept :exec
-- Tira as taxas que saíram da tela (as que ficam são atualizadas no lugar).
DELETE FROM card_fee_rates
WHERE acquirer_id = @acquirer_id
  AND NOT (modality || ':' || installments = ANY (@keep::text[])); -- chaves "credit:3"

-- name: UpsertCardFeeRate :exec
INSERT INTO card_fee_rates (acquirer_id, modality, installments, fee_percent, settlement_days)
VALUES (@acquirer_id, @modality, @installments, @fee_percent, @settlement_days)
ON CONFLICT (acquirer_id, modality, installments)
DO UPDATE SET fee_percent = EXCLUDED.fee_percent, settlement_days = EXCLUDED.settlement_days
WHERE (card_fee_rates.fee_percent, card_fee_rates.settlement_days) IS DISTINCT FROM (EXCLUDED.fee_percent, EXCLUDED.settlement_days);

-- name: GetCompanyBankAccount :one
SELECT id FROM bank_accounts WHERE id = @id AND company_id IS NOT NULL;

-- name: AuditCardAcquirerNames :many
SELECT id, name FROM card_acquirers WHERE id = ANY (@ids::bigint[]);
