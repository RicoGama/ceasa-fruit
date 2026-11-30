-- Vendas (etapa 1): o pedido/venda com itens, entrega e pagamento.
--
-- Uma venda só, com situação: no balcão ela nasce entregue; no pedido por
-- telefone/WhatsApp passa por separação e entrega.
--   confirmed (confirmado) -> separated (separado) -> delivered (entregue)
--   confirmed | separated -> cancelled
-- Entregue não se cancela: depois vai ser desfeita por devolução, com registro.
--
-- Ainda não: baixa no estoque (vem com o estoque por lote), nota fiscal,
-- contas a receber e preço do dia (próximas etapas).

-- +goose Up
-- Numeração sem buracos: a linha é travada na transação da venda (se a venda
-- for desfeita, o número volta).
CREATE TABLE sale_numbers (
    id   SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    last BIGINT   NOT NULL DEFAULT 0
);
INSERT INTO sale_numbers DEFAULT VALUES;

CREATE TABLE sales (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    number          BIGINT       NOT NULL UNIQUE,
    customer_id     BIGINT       REFERENCES customers (party_id), -- vazio = consumidor no balcão
    channel         TEXT         NOT NULL CHECK (channel IN ('counter', 'phone', 'whatsapp', 'salesperson', 'website')),
    salesperson_id  BIGINT       REFERENCES users (id),
    status          TEXT         NOT NULL CHECK (status IN ('confirmed', 'separated', 'delivered', 'cancelled')),
    delivery_mode   TEXT         NOT NULL CHECK (delivery_mode IN ('pickup', 'delivery')),
    delivery_date   DATE,
    payment_term_id BIGINT       REFERENCES payment_terms (id),
    subtotal        money_amount NOT NULL,          -- soma dos itens sem desconto
    discount        money_amount NOT NULL DEFAULT 0, -- descontos dos itens
    total           money_amount NOT NULL CHECK (total >= 0),
    notes           TEXT,
    cancel_reason   TEXT,
    created_by      BIGINT       REFERENCES users (id),
    sold_at         TIMESTAMPTZ  NOT NULL DEFAULT now(),
    delivered_at    TIMESTAMPTZ,
    cancelled_at    TIMESTAMPTZ,
    version         INTEGER      NOT NULL DEFAULT 1,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CHECK (total = subtotal - discount),
    CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)),
    CHECK ((status = 'delivered') = (delivered_at IS NOT NULL))
);
CREATE INDEX sales_status_idx ON sales (status, sold_at DESC);
CREATE INDEX sales_customer_idx ON sales (customer_id, sold_at DESC);
CREATE INDEX sales_sold_at_idx ON sales (sold_at DESC);

CREATE TABLE sale_items (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sale_id        BIGINT          NOT NULL REFERENCES sales (id) ON DELETE CASCADE,
    position       SMALLINT        NOT NULL,
    product_id     BIGINT          NOT NULL REFERENCES products (id),
    -- Como foi vendido: na unidade de estoque (caixa...), a quilo, ou numa
    -- embalagem (pilha, pallet).
    unit_kind      TEXT            NOT NULL CHECK (unit_kind IN ('stock', 'kg', 'packaging')),
    packaging_id   BIGINT          REFERENCES product_packagings (id),
    unit_label     TEXT            NOT NULL,        -- "caixa", "kg", "Pilha (40 cx)": como estava na hora
    quantity       quantity_amount NOT NULL CHECK (quantity > 0),
    -- A mesma quantidade em unidades de estoque (para a baixa no estoque).
    -- A quilo, usa o peso médio da caixa. Vazio = embalagem de quantidade variável.
    stock_quantity quantity_amount,
    unit_price     money_amount    NOT NULL CHECK (unit_price >= 0),
    gross          money_amount    NOT NULL,        -- quantidade x preço
    discount       money_amount    NOT NULL DEFAULT 0 CHECK (discount >= 0),
    total          money_amount    NOT NULL CHECK (total >= 0),
    CHECK ((unit_kind = 'packaging') = (packaging_id IS NOT NULL)),
    CHECK (total = gross - discount)
);
CREATE INDEX sale_items_sale_idx ON sale_items (sale_id, position);
CREATE INDEX sale_items_product_idx ON sale_items (product_id);

CREATE TABLE sale_installments (
    id       BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sale_id  BIGINT       NOT NULL REFERENCES sales (id) ON DELETE CASCADE,
    number   SMALLINT     NOT NULL,
    due_date DATE         NOT NULL,
    amount   money_amount NOT NULL CHECK (amount > 0),
    method   TEXT         NOT NULL CHECK (method IN ('cash', 'pix', 'card', 'boleto', 'check', 'credit')),
    UNIQUE (sale_id, number)
);

-- Desconto máximo que cada papel pode dar numa venda (vazio = sem limite).
ALTER TABLE roles ADD COLUMN max_discount_percent percent_rate CHECK (max_discount_percent BETWEEN 0 AND 100);
UPDATE roles SET max_discount_percent = 5 WHERE key = 'seller';

CREATE TRIGGER sales_notify AFTER INSERT OR UPDATE OR DELETE ON sales
    FOR EACH ROW EXECUTE FUNCTION notify_change('sales', 'id');
CREATE TRIGGER sales_audit AFTER INSERT OR UPDATE OR DELETE ON sales
    FOR EACH ROW EXECUTE FUNCTION audit_row('sale', 'id', '');
CREATE TRIGGER sale_items_audit AFTER INSERT OR UPDATE OR DELETE ON sale_items
    FOR EACH ROW EXECUTE FUNCTION audit_row('sale', 'sale_id', 'position');
CREATE TRIGGER sale_installments_audit AFTER INSERT OR UPDATE OR DELETE ON sale_installments
    FOR EACH ROW EXECUTE FUNCTION audit_row('sale', 'sale_id', '');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES
    ('manager', 'sales.view'), ('manager', 'sales.edit'),
    ('seller',  'sales.view'), ('seller',  'sales.edit'),
    ('finance', 'sales.view'),
    ('checker', 'sales.view')
) AS p (role_key, permission) ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission IN ('sales.view', 'sales.edit');
ALTER TABLE roles DROP COLUMN max_discount_percent;
DROP TABLE sale_installments;
DROP TABLE sale_items;
DROP TABLE sales;
DROP TABLE sale_numbers;
