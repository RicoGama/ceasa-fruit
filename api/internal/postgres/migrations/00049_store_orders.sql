-- +goose Up
-- Mapa de pedido por lojas: a rede de supermercados manda, numa grade, quanto
-- de cada produto vai para cada loja. O mapa vira uma venda por loja (com a
-- sua separação, entrega e nota), mais a separação geral e o romaneio.

-- Lojas (pontos de entrega) de um cliente. A loja pode ter o próprio
-- cadastro de cliente (filial com CNPJ): a venda e a nota saem no nome dela;
-- senão saem no nome do cliente do mapa.
CREATE TABLE customer_stores (
    id                  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id         BIGINT      NOT NULL REFERENCES customers (party_id) ON DELETE CASCADE,
    code                TEXT        NOT NULL CHECK (length(trim(code)) > 0), -- o código da loja na rede (63, 65...)
    name                TEXT        NOT NULL CHECK (length(trim(name)) > 0),
    billing_customer_id BIGINT      REFERENCES customers (party_id),           -- filial com cadastro próprio
    address             TEXT,
    notes               TEXT,
    active              BOOLEAN     NOT NULL DEFAULT true,
    position            INTEGER     NOT NULL DEFAULT 0,                         -- ordem das colunas do mapa
    version             INTEGER     NOT NULL DEFAULT 1,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX customer_stores_code_idx ON customer_stores (customer_id, lower(code));

-- O produto como o cliente chama: código e descrição no sistema dele, e
-- quantas unidades dele (kg, unidade) formam uma unidade nossa de estoque
-- (a caixa de 20 kg: fator 20). O preço do mapa é por unidade dele.
CREATE TABLE customer_products (
    id                   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id          BIGINT          NOT NULL REFERENCES customers (party_id) ON DELETE CASCADE,
    customer_code        TEXT            NOT NULL CHECK (length(trim(customer_code)) > 0),
    customer_description TEXT,
    product_id           BIGINT          NOT NULL REFERENCES products (id),
    factor               quantity_amount NOT NULL DEFAULT 1 CHECK (factor > 0),
    version              INTEGER         NOT NULL DEFAULT 1,
    created_at           TIMESTAMPTZ     NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ     NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX customer_products_code_idx ON customer_products (customer_id, lower(customer_code));

-- O mapa.
--   draft      montando / conferindo (dá para mudar tudo)
--   confirmed  virou as vendas (uma por loja)
--   cancelled  desistiu (antes de confirmar)
CREATE TABLE store_orders (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id    BIGINT      NOT NULL REFERENCES customers (party_id),
    unit_id        BIGINT      NOT NULL REFERENCES units (id),       -- o box que atende
    status         TEXT        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'confirmed', 'cancelled')),
    delivery_date  DATE        NOT NULL,
    notes          TEXT,
    source_file    TEXT,                                            -- a planilha importada
    inbox_order_id BIGINT      REFERENCES inbox_orders (id),
    created_by     BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    confirmed_by   BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    confirmed_at   TIMESTAMPTZ,
    cancel_reason  TEXT,
    version        INTEGER     NOT NULL DEFAULT 1,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'confirmed') = (confirmed_at IS NOT NULL)),
    CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL))
);
CREATE INDEX store_orders_status_idx ON store_orders (status, delivery_date DESC);

-- As linhas (produtos) do mapa, com o preço por unidade do cliente.
CREATE TABLE store_order_lines (
    id                   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    store_order_id       BIGINT          NOT NULL REFERENCES store_orders (id) ON DELETE CASCADE,
    position             INTEGER         NOT NULL,
    product_id           BIGINT          NOT NULL REFERENCES products (id),
    customer_code        TEXT,
    customer_description TEXT,
    factor               quantity_amount NOT NULL DEFAULT 1 CHECK (factor > 0),
    unit_price           money_amount    NOT NULL CHECK (unit_price >= 0), -- por unidade do cliente
    UNIQUE (store_order_id, position)
);

-- As células: quanto de cada linha vai para cada loja (unidade do cliente).
CREATE TABLE store_order_cells (
    line_id  BIGINT          NOT NULL REFERENCES store_order_lines (id) ON DELETE CASCADE,
    store_id BIGINT          NOT NULL REFERENCES customer_stores (id),
    quantity quantity_amount NOT NULL CHECK (quantity > 0),
    PRIMARY KEY (line_id, store_id)
);

-- A venda que saiu do mapa para cada loja.
ALTER TABLE sales
    ADD COLUMN store_order_id    BIGINT REFERENCES store_orders (id),
    ADD COLUMN customer_store_id BIGINT REFERENCES customer_stores (id),
    ADD CONSTRAINT sales_store_order CHECK ((store_order_id IS NULL) = (customer_store_id IS NULL));
CREATE UNIQUE INDEX sales_store_order_store_idx ON sales (store_order_id, customer_store_id) WHERE status <> 'cancelled';

-- O pedido recebido (caixa de entrada) que virou mapa.
ALTER TABLE inbox_orders ADD COLUMN store_order_id BIGINT REFERENCES store_orders (id);
-- +goose StatementBegin
DO $$
DECLARE c text;
BEGIN
    SELECT conname INTO c FROM pg_constraint
    WHERE conrelid = 'inbox_orders'::regclass
      AND regexp_replace(pg_get_constraintdef(oid), '[() ]', '', 'g') = 'CHECKstatus=''converted''::text=sale_idISNOTNULL';
    EXECUTE format('ALTER TABLE inbox_orders DROP CONSTRAINT %I', c);
END
$$;
-- +goose StatementEnd
ALTER TABLE inbox_orders ADD CONSTRAINT inbox_orders_converted
    CHECK ((status = 'converted') = (sale_id IS NOT NULL OR store_order_id IS NOT NULL));

CREATE TRIGGER customer_stores_notify AFTER INSERT OR UPDATE OR DELETE ON customer_stores
    FOR EACH ROW EXECUTE FUNCTION notify_change('customers', 'customer_id');
CREATE TRIGGER customer_stores_audit AFTER INSERT OR UPDATE OR DELETE ON customer_stores
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'customer_id', 'position');
CREATE TRIGGER customer_products_notify AFTER INSERT OR UPDATE OR DELETE ON customer_products
    FOR EACH ROW EXECUTE FUNCTION notify_change('customers', 'customer_id');
CREATE TRIGGER customer_products_audit AFTER INSERT OR UPDATE OR DELETE ON customer_products
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'customer_id', '');
CREATE TRIGGER store_orders_notify AFTER INSERT OR UPDATE OR DELETE ON store_orders
    FOR EACH ROW EXECUTE FUNCTION notify_change('store_orders', 'id');
CREATE TRIGGER store_orders_audit AFTER INSERT OR UPDATE OR DELETE ON store_orders
    FOR EACH ROW EXECUTE FUNCTION audit_row('store_order', 'id', '');
CREATE TRIGGER store_order_lines_audit AFTER INSERT OR UPDATE OR DELETE ON store_order_lines
    FOR EACH ROW EXECUTE FUNCTION audit_row('store_order', 'store_order_id', 'position');

-- +goose Down
ALTER TABLE inbox_orders DROP CONSTRAINT inbox_orders_converted;
UPDATE inbox_orders SET status = 'new', store_order_id = NULL WHERE store_order_id IS NOT NULL AND sale_id IS NULL;
ALTER TABLE inbox_orders DROP COLUMN store_order_id;
ALTER TABLE inbox_orders ADD CONSTRAINT inbox_orders_check CHECK ((status = 'converted') = (sale_id IS NOT NULL));
DROP INDEX sales_store_order_store_idx;
ALTER TABLE sales DROP CONSTRAINT sales_store_order, DROP COLUMN store_order_id, DROP COLUMN customer_store_id;
DROP TABLE store_order_cells;
DROP TABLE store_order_lines;
DROP TABLE store_orders;
DROP TABLE customer_products;
DROP TABLE customer_stores;
