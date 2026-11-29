-- Condições de pagamento: "à vista", "30 dias", "7/14/21", "30/60/90"...
--
-- Cada condição é a lista de dias até o vencimento de cada parcela, contados
-- da data da nota (ou da compra). O valor é dividido em partes iguais e os
-- centavos que sobram vão para as primeiras parcelas (internal/paymentterm).
--   À vista   = {0}
--   30 dias   = {30}
--   7/14/21   = {7, 14, 21}  (3 parcelas)
--
-- Fornecedor e cliente têm uma condição padrão (cada compra ou venda pode
-- usar outra). O fornecedor tinha só um número de dias (payment_term_days):
-- vira a condição equivalente.

-- +goose Up
CREATE TABLE payment_terms (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       TEXT        NOT NULL,
    days       SMALLINT[]  NOT NULL CHECK (cardinality(days) BETWEEN 1 AND 24 AND 0 <= ALL (days) AND 730 >= ALL (days)),
    active     BOOLEAN     NOT NULL DEFAULT true,
    version    INTEGER     NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX payment_terms_name_idx ON payment_terms (lower(name));
-- Duas condições ativas com os mesmos prazos seriam a mesma coisa.
CREATE UNIQUE INDEX payment_terms_days_idx ON payment_terms (days) WHERE active;

CREATE TRIGGER payment_terms_notify AFTER INSERT OR UPDATE OR DELETE ON payment_terms
    FOR EACH ROW EXECUTE FUNCTION notify_change('payment_terms', 'id');
CREATE TRIGGER payment_terms_audit AFTER INSERT OR UPDATE OR DELETE ON payment_terms
    FOR EACH ROW EXECUTE FUNCTION audit_row('payment_term', 'id', '');

-- As mais comuns na CEASA (o administrador ajusta na tela).
INSERT INTO payment_terms (name, days) VALUES
    ('À vista', '{0}'),
    ('7 dias', '{7}'),
    ('14 dias', '{14}'),
    ('21 dias', '{21}'),
    ('28 dias', '{28}'),
    ('30 dias', '{30}'),
    ('7/14', '{7,14}'),
    ('7/14/21', '{7,14,21}'),
    ('30/60', '{30,60}'),
    ('30/60/90', '{30,60,90}');

-- O prazo que os fornecedores já tinham vira condição (cria a que faltar).
INSERT INTO payment_terms (name, days)
SELECT DISTINCT s.payment_term_days || ' dias', ARRAY[s.payment_term_days]::smallint[]
FROM suppliers s
WHERE NOT EXISTS (SELECT 1 FROM payment_terms t WHERE t.days = ARRAY[s.payment_term_days]::smallint[]);

ALTER TABLE suppliers ADD COLUMN default_payment_term_id BIGINT REFERENCES payment_terms (id);
UPDATE suppliers s
SET default_payment_term_id = t.id
FROM payment_terms t
WHERE t.days = ARRAY[s.payment_term_days]::smallint[];
ALTER TABLE suppliers DROP COLUMN payment_term_days;

ALTER TABLE customers ADD COLUMN default_payment_term_id BIGINT REFERENCES payment_terms (id);

-- Quem pode cadastrar condições (o administrador tem todas as permissões).
INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES ('manager', 'payment_terms.edit'), ('finance', 'payment_terms.edit')) AS p (role_key, permission)
  ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'payment_terms.edit';
ALTER TABLE customers DROP COLUMN default_payment_term_id;
ALTER TABLE suppliers ADD COLUMN payment_term_days INTEGER NOT NULL DEFAULT 0 CHECK (payment_term_days BETWEEN 0 AND 365);
UPDATE suppliers s SET payment_term_days = least(t.days[cardinality(t.days)], 365)
FROM payment_terms t WHERE t.id = s.default_payment_term_id;
ALTER TABLE suppliers DROP COLUMN default_payment_term_id;
DROP TABLE payment_terms;
