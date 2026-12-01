-- +goose Up
-- Base fiscal (vendas, etapa 5a): configuração da emissão, grupos e regras de
-- imposto e a nota fiscal gerada a partir da venda. A transmissão à SEFAZ vem
-- nas próximas partes; aqui a nota nasce como rascunho, com os impostos
-- calculados e a lista do que falta para poder emitir.

-- Configuração da emissão (registro único).
CREATE TABLE fiscal_settings (
    id               SMALLINT    PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    environment      TEXT        NOT NULL DEFAULT 'homologation' CHECK (environment IN ('homologation', 'production')),
    nfe_series       SMALLINT    NOT NULL DEFAULT 1 CHECK (nfe_series BETWEEN 0 AND 999),
    nfce_series      SMALLINT    NOT NULL DEFAULT 1 CHECK (nfce_series BETWEEN 0 AND 999),
    nfce_csc_id      TEXT        CHECK (nfce_csc_id ~ '^[0-9]{1,6}$'), -- identificador do CSC (token da NFC-e)
    nfce_csc         BYTEA,                                          -- o CSC, criptografado
    operation_nature TEXT        NOT NULL DEFAULT 'Venda de mercadoria',
    additional_info  TEXT,                                           -- informações complementares de toda nota
    version          INTEGER     NOT NULL DEFAULT 1,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((nfce_csc_id IS NULL) = (nfce_csc IS NULL))
);
INSERT INTO fiscal_settings DEFAULT VALUES;

-- Grupos fiscais: produtos com o mesmo tratamento de imposto (hortifrúti in
-- natura, ovos, industrializados...). Cada grupo tem uma regra para venda
-- dentro do estado e outra para fora. Só vale em produção depois de o
-- contador validar.
CREATE TABLE tax_groups (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         TEXT        NOT NULL,
    description  TEXT,
    validated_by TEXT,        -- quem (o contador) conferiu as regras
    validated_at TIMESTAMPTZ,
    version      INTEGER     NOT NULL DEFAULT 1,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((validated_by IS NULL) = (validated_at IS NULL))
);
CREATE UNIQUE INDEX tax_groups_name_idx ON tax_groups (lower(name));

CREATE TABLE tax_rules (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tax_group_id  BIGINT       NOT NULL REFERENCES tax_groups (id) ON DELETE CASCADE,
    destination   TEXT         NOT NULL CHECK (destination IN ('internal', 'interstate')),
    cfop          CHAR(4)      NOT NULL CHECK (cfop ~ '^[1-7][0-9]{3}$'),
    icms_cst      VARCHAR(3)   NOT NULL CHECK (icms_cst ~ '^[0-9]{2,3}$'), -- CST (2 dígitos) ou CSOSN do Simples (3)
    icms_rate     percent_rate NOT NULL DEFAULT 0 CHECK (icms_rate BETWEEN 0 AND 100),
    pis_cst       CHAR(2)      NOT NULL CHECK (pis_cst ~ '^[0-9]{2}$'),
    pis_rate      percent_rate NOT NULL DEFAULT 0 CHECK (pis_rate BETWEEN 0 AND 100),
    cofins_cst    CHAR(2)      NOT NULL CHECK (cofins_cst ~ '^[0-9]{2}$'),
    cofins_rate   percent_rate NOT NULL DEFAULT 0 CHECK (cofins_rate BETWEEN 0 AND 100),
    ibs_cbs_cst   CHAR(3)      CHECK (ibs_cbs_cst ~ '^[0-9]{3}$'),     -- reforma tributária
    ibs_cbs_class CHAR(6)      CHECK (ibs_cbs_class ~ '^[0-9]{6}$'),   -- cClassTrib
    UNIQUE (tax_group_id, destination)
);

ALTER TABLE products
    ADD COLUMN tax_group_id BIGINT REFERENCES tax_groups (id),
    ADD COLUMN cest         CHAR(7) CHECK (cest ~ '^[0-9]{7}$');

-- Ponto de partida para o contador conferir (NÃO validado): hortifrúti in
-- natura sai com ICMS isento (CST 40) e PIS/COFINS com alíquota zero (CST 06).
-- Os industrializados ficam sem regra até o contador definir.
WITH g AS (
    INSERT INTO tax_groups (name, description)
    VALUES ('Hortifrúti in natura', 'Frutas, legumes e verduras frescos. Ponto de partida: confira com o contador.')
    RETURNING id
)
INSERT INTO tax_rules (tax_group_id, destination, cfop, icms_cst, pis_cst, cofins_cst)
SELECT id, d.destination, d.cfop, '40', '06', '06'
FROM g, (VALUES ('internal', '5102'), ('interstate', '6102')) AS d (destination, cfop);
INSERT INTO tax_groups (name, description) VALUES
    ('Ovos', 'Ovos in natura. Defina as regras com o contador.'),
    ('Industrializados e importados', 'Frutas secas, queijo, suco, importados... Defina as regras com o contador.');
UPDATE products SET tax_group_id = (SELECT id FROM tax_groups WHERE name = 'Hortifrúti in natura')
WHERE category IN ('fruit', 'vegetable', 'leafy');
UPDATE products SET tax_group_id = (SELECT id FROM tax_groups WHERE name = 'Ovos') WHERE category = 'egg';

-- A nota fiscal. Nasce rascunho a partir da venda; o número só é dado na
-- transmissão (assim não sobram números pulados, que exigiriam inutilização).
CREATE TABLE invoices (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sale_id          BIGINT       NOT NULL REFERENCES sales (id),
    model            SMALLINT     NOT NULL CHECK (model IN (55, 65)), -- 55 = NF-e, 65 = NFC-e
    environment      TEXT         NOT NULL CHECK (environment IN ('homologation', 'production')),
    series           SMALLINT     NOT NULL,
    number           INTEGER      CHECK (number BETWEEN 1 AND 999999999),
    status           TEXT         NOT NULL DEFAULT 'draft'
                     CHECK (status IN ('draft', 'authorized', 'rejected', 'cancelled')),
    destination      TEXT         NOT NULL CHECK (destination IN ('internal', 'interstate')),
    operation_nature TEXT         NOT NULL,
    recipient        JSONB        NOT NULL, -- destinatário como estava na hora (nome, documento, IE, endereço)
    total_products   money_amount NOT NULL,
    total_discount   money_amount NOT NULL,
    total            money_amount NOT NULL,
    icms_base        money_amount NOT NULL,
    icms_value       money_amount NOT NULL,
    pis_value        money_amount NOT NULL,
    cofins_value     money_amount NOT NULL,
    issues           JSONB        NOT NULL DEFAULT '[]', -- o que falta para emitir
    access_key       CHAR(44)     UNIQUE,
    protocol         TEXT,
    status_reason    TEXT,
    xml              TEXT,
    created_by       BIGINT       REFERENCES users (id),
    version          INTEGER      NOT NULL DEFAULT 1,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (environment, model, series, number),
    CHECK (total = total_products - total_discount)
);
-- Uma nota ativa (rascunho ou autorizada) por venda.
CREATE UNIQUE INDEX invoices_active_sale_idx ON invoices (sale_id) WHERE status IN ('draft', 'authorized');
CREATE INDEX invoices_created_idx ON invoices (created_at DESC);

CREATE TABLE invoice_items (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    invoice_id    BIGINT          NOT NULL REFERENCES invoices (id) ON DELETE CASCADE,
    position      SMALLINT        NOT NULL,
    product_id    BIGINT          NOT NULL REFERENCES products (id),
    description   TEXT            NOT NULL,
    ncm           CHAR(8),
    cest          CHAR(7),
    cfop          CHAR(4),
    origin        SMALLINT        NOT NULL,
    unit          TEXT            NOT NULL, -- unidade comercial (CX, KG, UN...)
    quantity      quantity_amount NOT NULL,
    unit_price    money_amount    NOT NULL,
    gross         money_amount    NOT NULL,
    discount      money_amount    NOT NULL,
    total         money_amount    NOT NULL,
    icms_cst      VARCHAR(3),
    icms_base     money_amount    NOT NULL DEFAULT 0,
    icms_rate     percent_rate    NOT NULL DEFAULT 0,
    icms_value    money_amount    NOT NULL DEFAULT 0,
    pis_cst       CHAR(2),
    pis_rate      percent_rate    NOT NULL DEFAULT 0,
    pis_value     money_amount    NOT NULL DEFAULT 0,
    cofins_cst    CHAR(2),
    cofins_rate   percent_rate    NOT NULL DEFAULT 0,
    cofins_value  money_amount    NOT NULL DEFAULT 0,
    ibs_cbs_cst   CHAR(3),
    ibs_cbs_class CHAR(6),
    UNIQUE (invoice_id, position)
);

-- Tempo real e histórico.
CREATE TRIGGER fiscal_settings_notify AFTER INSERT OR UPDATE OR DELETE ON fiscal_settings
    FOR EACH ROW EXECUTE FUNCTION notify_change('fiscal', 'id');
CREATE TRIGGER fiscal_settings_audit AFTER INSERT OR UPDATE OR DELETE ON fiscal_settings
    FOR EACH ROW EXECUTE FUNCTION audit_row('fiscal_settings', 'id', 'nfce_csc');
CREATE TRIGGER tax_groups_notify AFTER INSERT OR UPDATE OR DELETE ON tax_groups
    FOR EACH ROW EXECUTE FUNCTION notify_change('fiscal', 'id');
CREATE TRIGGER tax_groups_audit AFTER INSERT OR UPDATE OR DELETE ON tax_groups
    FOR EACH ROW EXECUTE FUNCTION audit_row('tax_group', 'id', '');
CREATE TRIGGER tax_rules_notify AFTER INSERT OR UPDATE OR DELETE ON tax_rules
    FOR EACH ROW EXECUTE FUNCTION notify_change('fiscal', 'tax_group_id');
CREATE TRIGGER tax_rules_audit AFTER INSERT OR UPDATE OR DELETE ON tax_rules
    FOR EACH ROW EXECUTE FUNCTION audit_row('tax_group', 'tax_group_id', '');
CREATE TRIGGER invoices_notify AFTER INSERT OR UPDATE OR DELETE ON invoices
    FOR EACH ROW EXECUTE FUNCTION notify_change('invoices', 'id');
CREATE TRIGGER invoices_audit AFTER INSERT OR UPDATE OR DELETE ON invoices
    FOR EACH ROW EXECUTE FUNCTION audit_row('invoice', 'id', 'xml,issues,recipient');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES
    ('manager', 'invoices.view'), ('manager', 'invoices.edit'), ('manager', 'fiscal.edit'),
    ('finance', 'invoices.view'), ('finance', 'invoices.edit'),
    ('seller',  'invoices.view')
) AS p (role_key, permission) ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission IN ('invoices.view', 'invoices.edit', 'fiscal.edit');
DROP TABLE invoice_items;
DROP TABLE invoices;
ALTER TABLE products DROP COLUMN cest, DROP COLUMN tax_group_id;
DROP TABLE tax_rules;
DROP TABLE tax_groups;
DROP TABLE fiscal_settings;
