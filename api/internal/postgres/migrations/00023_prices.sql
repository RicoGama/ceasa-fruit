-- +goose Up
-- Preços (vendas, etapa 2).
--
-- Preço do dia: o preço de cada produto, em cada forma de vender (unidade de
-- estoque, quilo, embalagem), num dia. Na CEASA o preço muda todo dia; quando
-- o dia ainda não tem preço, vale o do último dia que teve.
--
-- Tabela de preço: para clientes com preço especial. Pode ter um ajuste em %
-- sobre o preço do dia (-5 = 5% abaixo) e/ou preços próprios de alguns
-- produtos, que valem no lugar do preço do dia.

CREATE TABLE daily_prices (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    price_date   DATE         NOT NULL,
    product_id   BIGINT       NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    unit_kind    TEXT         NOT NULL CHECK (unit_kind IN ('stock', 'kg', 'packaging')),
    packaging_id BIGINT       REFERENCES product_packagings (id) ON DELETE CASCADE,
    price        money_amount NOT NULL CHECK (price >= 0),
    updated_by   BIGINT       REFERENCES users (id),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CHECK ((unit_kind = 'packaging') = (packaging_id IS NOT NULL))
);
-- Um preço por produto/forma por dia; o mesmo índice acha o último dia com preço.
CREATE UNIQUE INDEX daily_prices_unique_idx
    ON daily_prices (product_id, unit_kind, coalesce(packaging_id, 0), price_date);
CREATE INDEX daily_prices_date_idx ON daily_prices (price_date);

CREATE TABLE price_tables (
    id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name               TEXT         NOT NULL,
    adjustment_percent percent_rate NOT NULL DEFAULT 0 CHECK (adjustment_percent BETWEEN -100 AND 100),
    notes              TEXT,
    active             BOOLEAN      NOT NULL DEFAULT true,
    version            INTEGER      NOT NULL DEFAULT 1,
    created_at         TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ  NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX price_tables_name_idx ON price_tables (lower(name));

CREATE TABLE price_table_items (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    price_table_id BIGINT       NOT NULL REFERENCES price_tables (id) ON DELETE CASCADE,
    product_id     BIGINT       NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    unit_kind      TEXT         NOT NULL CHECK (unit_kind IN ('stock', 'kg', 'packaging')),
    packaging_id   BIGINT       REFERENCES product_packagings (id) ON DELETE CASCADE,
    price          money_amount NOT NULL CHECK (price >= 0),
    CHECK ((unit_kind = 'packaging') = (packaging_id IS NOT NULL))
);
CREATE UNIQUE INDEX price_table_items_unique_idx
    ON price_table_items (price_table_id, product_id, unit_kind, coalesce(packaging_id, 0));

ALTER TABLE customers ADD COLUMN price_table_id BIGINT REFERENCES price_tables (id);

-- O preço de tabela na hora da venda (preço do dia, já com a tabela do
-- cliente). Vender abaixo dele conta como desconto para o limite do papel.
ALTER TABLE sale_items ADD COLUMN list_price money_amount CHECK (list_price >= 0);

-- Tempo real e histórico. O preço do dia entra no histórico do produto.
CREATE TRIGGER daily_prices_notify AFTER INSERT OR UPDATE OR DELETE ON daily_prices
    FOR EACH ROW EXECUTE FUNCTION notify_change('daily_prices', 'product_id');
CREATE TRIGGER daily_prices_audit AFTER INSERT OR UPDATE OR DELETE ON daily_prices
    FOR EACH ROW EXECUTE FUNCTION audit_row('product', 'product_id', 'updated_by');
CREATE TRIGGER price_tables_notify AFTER INSERT OR UPDATE OR DELETE ON price_tables
    FOR EACH ROW EXECUTE FUNCTION notify_change('price_tables', 'id');
CREATE TRIGGER price_tables_audit AFTER INSERT OR UPDATE OR DELETE ON price_tables
    FOR EACH ROW EXECUTE FUNCTION audit_row('price_table', 'id', '');
CREATE TRIGGER price_table_items_notify AFTER INSERT OR UPDATE OR DELETE ON price_table_items
    FOR EACH ROW EXECUTE FUNCTION notify_change('price_tables', 'price_table_id');
CREATE TRIGGER price_table_items_audit AFTER INSERT OR UPDATE OR DELETE ON price_table_items
    FOR EACH ROW EXECUTE FUNCTION audit_row('price_table', 'price_table_id', '');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, 'prices.edit' FROM roles r WHERE r.key = 'manager'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'prices.edit';
ALTER TABLE sale_items DROP COLUMN list_price;
ALTER TABLE customers DROP COLUMN price_table_id;
DROP TABLE price_table_items;
DROP TABLE price_tables;
DROP TABLE daily_prices;
