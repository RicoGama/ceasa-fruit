-- name: ListPaymentTerms :many
-- Ordem: à vista primeiro, depois pelo prazo da última parcela e pelo número de parcelas.
SELECT * FROM payment_terms
WHERE (sqlc.arg('include_inactive')::boolean OR active)
ORDER BY active DESC, days[cardinality(days)], cardinality(days), name;

-- name: GetPaymentTerm :one
SELECT * FROM payment_terms WHERE id = @id;

-- name: CreatePaymentTerm :one
INSERT INTO payment_terms (name, days) VALUES (@name, @days)
RETURNING *;

-- name: UpdatePaymentTerm :one
UPDATE payment_terms
SET name = @name, days = @days, active = @active, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version
RETURNING *;

-- name: DeactivatePaymentTerm :execrows
UPDATE payment_terms SET active = false, version = version + 1, updated_at = now()
WHERE id = @id AND active;

-- name: CountPaymentTermUses :one
-- Quantos fornecedores e clientes usam a condição como padrão.
SELECT ((SELECT count(*) FROM suppliers s WHERE s.default_payment_term_id = sqlc.arg('id')::bigint)
      + (SELECT count(*) FROM customers c WHERE c.default_payment_term_id = sqlc.arg('id')::bigint))::bigint AS uses;
