-- name: ListChecks :many
SELECT c.*, f.code AS bank_code, f.short_name AS bank_short_name,
       p.trade_name AS party_trade_name, p.legal_name AS party_legal_name
FROM checks c
JOIN financial_institutions f ON f.ispb = c.ispb
LEFT JOIN parties p ON p.id = c.party_id
WHERE c.direction = @direction
  AND (sqlc.narg('status')::text IS NULL OR c.status = sqlc.narg('status'))
  AND (sqlc.narg('good_for_from')::date IS NULL OR c.good_for >= sqlc.narg('good_for_from'))
  AND (sqlc.narg('good_for_to')::date IS NULL OR c.good_for <= sqlc.narg('good_for_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR c.number LIKE like_escape(sqlc.narg('search')) || '%'
       OR unaccent(c.issuer_name) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%'
       OR unaccent(coalesce(p.trade_name, p.legal_name, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
ORDER BY c.good_for, c.id
LIMIT sqlc.arg('max_rows')::int OFFSET sqlc.arg('skip')::int;

-- name: CountChecks :one
SELECT count(*)
FROM checks c
LEFT JOIN parties p ON p.id = c.party_id
WHERE c.direction = @direction
  AND (sqlc.narg('status')::text IS NULL OR c.status = sqlc.narg('status'))
  AND (sqlc.narg('good_for_from')::date IS NULL OR c.good_for >= sqlc.narg('good_for_from'))
  AND (sqlc.narg('good_for_to')::date IS NULL OR c.good_for <= sqlc.narg('good_for_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR c.number LIKE like_escape(sqlc.narg('search')) || '%'
       OR unaccent(c.issuer_name) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%'
       OR unaccent(coalesce(p.trade_name, p.legal_name, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%');

-- name: CheckTotals :many
-- Quantos e quanto em cada situação (o resumo do topo da tela).
SELECT status, count(*)::int AS quantity, sum(amount)::money_amount AS total
FROM checks WHERE direction = @direction
GROUP BY status;

-- name: GetCheck :one
SELECT c.*, f.code AS bank_code, f.short_name AS bank_short_name, f.name AS bank_name,
       p.trade_name AS party_trade_name, p.legal_name AS party_legal_name
FROM checks c
JOIN financial_institutions f ON f.ispb = c.ispb
LEFT JOIN parties p ON p.id = c.party_id
WHERE c.id = @id;

-- name: CreateCheck :one
INSERT INTO checks (direction, ispb, branch, account, number, amount, issue_date, good_for,
                    issuer_name, issuer_document, party_id, company_account_id, status, notes)
VALUES (@direction, @ispb, @branch, @account, @number, @amount, @issue_date, @good_for,
        @issuer_name, sqlc.narg('issuer_document'), sqlc.narg('party_id'), sqlc.narg('company_account_id'), @status, sqlc.narg('notes'))
RETURNING id;

-- name: UpdateCheckData :execrows
UPDATE checks
SET ispb = @ispb, branch = @branch, account = @account, number = @number, amount = @amount,
    issue_date = @issue_date, good_for = @good_for, issuer_name = @issuer_name,
    issuer_document = sqlc.narg('issuer_document'), party_id = sqlc.narg('party_id'),
    company_account_id = sqlc.narg('company_account_id'), notes = sqlc.narg('notes'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: SetCheckStatus :execrows
UPDATE checks
SET status = @status, returns_count = returns_count + sqlc.arg('add_returns')::smallint,
    company_account_id = coalesce(sqlc.narg('company_account_id'), company_account_id),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: CreateCheckMovement :exec
INSERT INTO check_movements (check_id, kind, occurred_on, company_account_id, party_id, return_reason, notes, created_by)
VALUES (@check_id, @kind, @occurred_on, sqlc.narg('company_account_id'), sqlc.narg('party_id'),
        sqlc.narg('return_reason'), sqlc.narg('notes'), sqlc.narg('created_by'));

-- name: ListCheckMovements :many
SELECT m.*, u.name AS created_by_name, p.trade_name AS party_trade_name, p.legal_name AS party_legal_name,
       f.code AS bank_code, a.branch AS account_branch, a.number AS account_number, a.label AS account_label
FROM check_movements m
LEFT JOIN users u ON u.id = m.created_by
LEFT JOIN parties p ON p.id = m.party_id
LEFT JOIN bank_accounts a ON a.id = m.company_account_id
LEFT JOIN financial_institutions f ON f.ispb = a.ispb
WHERE m.check_id = @check_id
ORDER BY m.id;

-- name: CountCheckMovements :one
SELECT count(*) FROM check_movements WHERE check_id = @check_id AND kind <> 'register';

-- name: IsCompanyBankAccount :one
SELECT EXISTS (SELECT 1 FROM bank_accounts WHERE id = @id AND company_id = 1);

-- name: IsSupplierParty :one
SELECT EXISTS (SELECT 1 FROM suppliers WHERE party_id = @id);

-- name: ListCompanyAccountOptions :many
-- Contas da empresa, para escolher onde depositar ou de onde sai o cheque.
SELECT a.id, a.branch, a.branch_digit, a.number, a.number_digit, a.label, a.is_default,
       f.code AS bank_code, f.short_name AS bank_short_name
FROM bank_accounts a
LEFT JOIN financial_institutions f ON f.ispb = a.ispb
WHERE a.company_id = 1
ORDER BY a.is_default DESC, a.position, a.id;
