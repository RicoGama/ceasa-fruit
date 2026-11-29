-- Contas bancárias, com o banco da lista do Banco Central.

-- name: ListPartyBankAccounts :many
SELECT sqlc.embed(a), f.code AS bank_code, f.short_name AS bank_short_name, f.name AS bank_name, f.listed AS bank_listed
FROM bank_accounts a
LEFT JOIN financial_institutions f ON f.ispb = a.ispb
WHERE a.party_id = @party_id
ORDER BY a.position, a.id;

-- name: ListCompanyBankAccounts :many
SELECT sqlc.embed(a), f.code AS bank_code, f.short_name AS bank_short_name, f.name AS bank_name, f.listed AS bank_listed
FROM bank_accounts a
LEFT JOIN financial_institutions f ON f.ispb = a.ispb
WHERE a.company_id = 1
ORDER BY a.position, a.id;

-- name: CreateBankAccount :one
INSERT INTO bank_accounts (
    party_id, company_id, ispb, legacy_bank, branch, branch_digit, number, number_digit,
    account_type, holder_name, holder_document, label, is_default, position,
    issues_boleto, boleto_wallet, boleto_agreement
) VALUES (
    sqlc.narg('party_id'), sqlc.narg('company_id'), sqlc.narg('ispb'), sqlc.narg('legacy_bank'),
    @branch, sqlc.narg('branch_digit'), @number, sqlc.narg('number_digit'),
    @account_type, sqlc.narg('holder_name'), sqlc.narg('holder_document'), sqlc.narg('label'), @is_default, @position,
    @issues_boleto, sqlc.narg('boleto_wallet'), sqlc.narg('boleto_agreement')
)
RETURNING id;

-- name: UpdateBankAccount :exec
UPDATE bank_accounts
SET ispb = sqlc.narg('ispb'), legacy_bank = sqlc.narg('legacy_bank'),
    branch = @branch, branch_digit = sqlc.narg('branch_digit'),
    number = @number, number_digit = sqlc.narg('number_digit'),
    account_type = @account_type, holder_name = sqlc.narg('holder_name'),
    holder_document = sqlc.narg('holder_document'), label = sqlc.narg('label'),
    is_default = @is_default, position = @position,
    issues_boleto = @issues_boleto, boleto_wallet = sqlc.narg('boleto_wallet'),
    boleto_agreement = sqlc.narg('boleto_agreement'), updated_at = now()
WHERE id = @id;

-- name: ClearBankAccountDefault :exec
-- Antes de marcar outra como principal (só pode haver uma por dono).
UPDATE bank_accounts SET is_default = false, updated_at = now()
WHERE id = @id AND is_default;

-- name: DeleteBankAccount :exec
DELETE FROM bank_accounts WHERE id = @id;

-- name: ListFinancialInstitutionsByISPB :many
SELECT ispb, listed FROM financial_institutions WHERE ispb = ANY (@ispbs::text[]);
