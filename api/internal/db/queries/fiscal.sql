-- Configuração fiscal -------------------------------------------------------------

-- name: GetFiscalSettings :one
SELECT * FROM fiscal_settings WHERE id = 1;

-- name: UpdateFiscalSettings :execrows
UPDATE fiscal_settings
SET environment = @environment, nfe_series = @nfe_series, nfce_series = @nfce_series,
    operation_nature = @operation_nature, additional_info = sqlc.narg('additional_info'),
    version = version + 1, updated_at = now()
WHERE id = 1 AND version = @version;

-- name: UpdateFiscalExtras :exec
UPDATE fiscal_settings
SET tech_cnpj = sqlc.narg('tech_cnpj'), tech_contact = sqlc.narg('tech_contact'), tech_email = sqlc.narg('tech_email'),
    tech_phone = sqlc.narg('tech_phone'),
    nfce_qrcode_url = coalesce(sqlc.narg('nfce_qrcode_url'), nfce_qrcode_url),
    nfce_consult_url = coalesce(sqlc.narg('nfce_consult_url'), nfce_consult_url)
WHERE id = 1;

-- name: GetNextInvoiceNumber :one
-- O próximo número (1 se a série ainda não tem sequência).
SELECT coalesce((SELECT next_number FROM invoice_sequences
                 WHERE environment = @environment AND model = @model AND series = @series), 1)::int AS next_number;

-- name: SetNextInvoiceNumber :exec
INSERT INTO invoice_sequences (environment, model, series, next_number)
VALUES (@environment, @model, @series, @next_number)
ON CONFLICT (environment, model, series) DO UPDATE SET next_number = excluded.next_number, updated_at = now()
WHERE invoice_sequences.next_number <> excluded.next_number;

-- name: LastInvoiceNumber :one
-- O maior número já usado (0 = nenhum), para não deixar voltar a numeração.
SELECT coalesce(max(number), 0)::int AS last FROM invoices
WHERE environment = @environment AND model = @model AND series = @series;

-- name: GetInvoiceSale :one
SELECT id, number, channel, delivery_mode, sold_at, total FROM sales WHERE id = @id;

-- name: ListInvoiceInstallments :many
SELECT number, due_date, amount, method FROM sale_installments WHERE sale_id = @sale_id ORDER BY number;

-- name: SetNfceCsc :exec
UPDATE fiscal_settings SET nfce_csc_id = sqlc.narg('nfce_csc_id'), nfce_csc = sqlc.narg('nfce_csc'),
    version = version + 1, updated_at = now()
WHERE id = 1;

-- Grupos e regras de imposto ------------------------------------------------------------

-- name: ListTaxGroups :many
SELECT g.*, (SELECT count(*) FROM products p WHERE p.tax_group_id = g.id AND p.active)::int AS products
FROM tax_groups g ORDER BY lower(g.name);

-- name: GetTaxGroup :one
SELECT * FROM tax_groups WHERE id = @id;

-- name: CreateTaxGroup :one
INSERT INTO tax_groups (name, description) VALUES (@name, sqlc.narg('description')) RETURNING id;

-- name: UpdateTaxGroup :execrows
UPDATE tax_groups
SET name = @name, description = sqlc.narg('description'),
    validated_by = sqlc.narg('validated_by'), validated_at = sqlc.narg('validated_at'),
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: ListTaxRules :many
SELECT * FROM tax_rules WHERE tax_group_id = ANY (@group_ids::bigint[]) ORDER BY tax_group_id, destination;

-- name: DeleteTaxRules :exec
DELETE FROM tax_rules WHERE tax_group_id = @tax_group_id;

-- name: CreateTaxRule :exec
INSERT INTO tax_rules (tax_group_id, destination, cfop, icms_cst, icms_rate, pis_cst, pis_rate, cofins_cst, cofins_rate, ibs_cbs_cst, ibs_cbs_class)
VALUES (@tax_group_id, @destination, @cfop, @icms_cst, @icms_rate, @pis_cst, @pis_rate, @cofins_cst, @cofins_rate,
        sqlc.narg('ibs_cbs_cst'), sqlc.narg('ibs_cbs_class'));

-- name: GetTaxRule :one
SELECT r.*, g.validated_at FROM tax_rules r JOIN tax_groups g ON g.id = r.tax_group_id
WHERE r.tax_group_id = @tax_group_id AND r.destination = @destination;

-- Nota a partir da venda -------------------------------------------------------------

-- name: GetInvoiceCompany :one
SELECT c.name, c.trade_name, c.document, c.state_registration, c.tax_regime, c.postal_code, c.street, c.number,
       c.complement, c.district, c.phone, c.city_id, ci.name AS city_name, ci.state_code, st.ibge_id AS state_ibge
FROM company c LEFT JOIN cities ci ON ci.id = c.city_id LEFT JOIN states st ON st.code = ci.state_code
WHERE c.id = 1;

-- name: GetInvoiceRecipient :one
SELECT p.id, p.person_type, p.document, p.legal_name, p.trade_name, p.state_registration, p.taxpayer_type,
       p.email, p.phone, p.postal_code, p.street, p.number, p.complement, p.district, p.city_id,
       ci.name AS city_name, ci.state_code
FROM parties p LEFT JOIN cities ci ON ci.id = p.city_id WHERE p.id = @id;

-- name: ListInvoiceSaleItems :many
SELECT i.id, i.position, i.product_id, i.line, i.unit_kind, i.unit_label, i.quantity, i.unit_price, i.gross, i.discount, i.total,
       pr.name, pr.variety, pr.grade, pr.stock_unit, pr.ncm, pr.cest, pr.origin, pr.tax_group_id,
       tg.name AS tax_group_name
FROM sale_items i
JOIN products pr ON pr.id = i.product_id
LEFT JOIN tax_groups tg ON tg.id = pr.tax_group_id
WHERE i.sale_id = @sale_id ORDER BY i.position;

-- name: GetActiveInvoiceBySale :one
SELECT * FROM invoices WHERE sale_id = @sale_id AND status IN ('draft', 'authorized');

-- name: LockSaleForInvoice :one
SELECT id, status, customer_id, channel, delivery_mode FROM sales WHERE id = @id FOR UPDATE;

-- name: DeleteDraftInvoice :exec
DELETE FROM invoices WHERE id = @id AND status = 'draft';

-- name: CreateInvoice :one
INSERT INTO invoices (sale_id, model, environment, series, destination, operation_nature, recipient,
                      total_products, total_discount, total, icms_base, icms_value, pis_value, cofins_value, issues, created_by)
VALUES (@sale_id, @model, @environment, @series, @destination, @operation_nature, @recipient,
        @total_products, @total_discount, @total, @icms_base, @icms_value, @pis_value, @cofins_value, @issues, sqlc.narg('created_by'))
RETURNING id;

-- name: CreateInvoiceItem :exec
INSERT INTO invoice_items (invoice_id, position, product_id, description, ncm, cest, cfop, origin, unit, quantity,
                           unit_price, gross, discount, total, icms_cst, icms_base, icms_rate, icms_value,
                           pis_cst, pis_rate, pis_value, cofins_cst, cofins_rate, cofins_value, ibs_cbs_cst, ibs_cbs_class)
VALUES (@invoice_id, @position, @product_id, @description, sqlc.narg('ncm'), sqlc.narg('cest'), sqlc.narg('cfop'), @origin,
        @unit, @quantity, @unit_price, @gross, @discount, @total, sqlc.narg('icms_cst'), @icms_base, @icms_rate, @icms_value,
        sqlc.narg('pis_cst'), @pis_rate, @pis_value, sqlc.narg('cofins_cst'), @cofins_rate, @cofins_value,
        sqlc.narg('ibs_cbs_cst'), sqlc.narg('ibs_cbs_class'));

-- name: GetInvoice :one
SELECT i.*, s.number AS sale_number FROM invoices i JOIN sales s ON s.id = i.sale_id WHERE i.id = @id;

-- name: ListInvoiceItems :many
SELECT * FROM invoice_items WHERE invoice_id = @invoice_id ORDER BY position;

-- name: ListInvoices :many
SELECT i.id, i.sale_id, s.number AS sale_number, i.model, i.environment, i.series, i.number, i.status, i.total,
       i.recipient, jsonb_array_length(i.issues)::int AS issue_count, i.created_at
FROM invoices i JOIN sales s ON s.id = i.sale_id
WHERE (sqlc.narg('status')::text IS NULL OR i.status = sqlc.narg('status'))
ORDER BY i.created_at DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: AuditTaxGroupNames :many
SELECT id, name FROM tax_groups WHERE id = ANY (@ids::bigint[]);

-- name: AuditInvoiceNames :many
SELECT i.id, (CASE i.model WHEN 55 THEN 'NF-e' ELSE 'NFC-e' END || coalesce(' nº ' || i.number, ' (rascunho)') ||
              ' da venda nº ' || s.number)::text AS name
FROM invoices i JOIN sales s ON s.id = i.sale_id WHERE i.id = ANY (@ids::bigint[]);
