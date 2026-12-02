-- +goose Up
-- Área do cliente, parte 3: pedido pelo site.
--
-- O pedido do cliente é separado da venda: pode ter item sem preço ("a
-- confirmar") e item sem estoque. Ele não mexe no estoque nem no contas a
-- receber. O box confirma lançando a venda (já preenchida a partir do
-- pedido); a venda fica ligada ao pedido. Ou recusa, com o motivo.
CREATE TABLE web_orders (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id   BIGINT      NOT NULL REFERENCES customers (party_id),
    account_id    BIGINT      REFERENCES portal_accounts (id) ON DELETE SET NULL, -- quem pediu
    status        TEXT        NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'accepted', 'rejected', 'cancelled')),
    delivery_mode TEXT        NOT NULL CHECK (delivery_mode IN ('pickup', 'delivery')),
    desired_date  DATE        NOT NULL,
    notes         TEXT,
    sale_id       BIGINT      UNIQUE REFERENCES sales (id),
    reject_reason TEXT,
    decided_at    TIMESTAMPTZ,
    decided_by    BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    version       INTEGER     NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'accepted') = (sale_id IS NOT NULL)),
    CHECK ((status = 'rejected') = (reject_reason IS NOT NULL)),
    CHECK ((status IN ('accepted', 'rejected')) = (decided_at IS NOT NULL))
);
CREATE INDEX web_orders_status_idx ON web_orders (status, created_at DESC);
CREATE INDEX web_orders_customer_idx ON web_orders (customer_id, created_at DESC);

CREATE TABLE web_order_items (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id     BIGINT          NOT NULL REFERENCES web_orders (id) ON DELETE CASCADE,
    position     SMALLINT        NOT NULL,
    product_id   BIGINT          NOT NULL REFERENCES products (id),
    unit_kind    TEXT            NOT NULL CHECK (unit_kind IN ('stock', 'kg', 'packaging')),
    packaging_id BIGINT          REFERENCES product_packagings (id),
    unit_label   TEXT            NOT NULL,
    quantity     quantity_amount NOT NULL CHECK (quantity > 0),
    quoted_price money_amount    CHECK (quoted_price >= 0), -- o preço que o cliente viu; vazio = a confirmar
    UNIQUE (order_id, position),
    CHECK ((unit_kind = 'packaging') = (packaging_id IS NOT NULL))
);

CREATE TRIGGER web_orders_notify AFTER INSERT OR UPDATE OR DELETE ON web_orders
    FOR EACH ROW EXECUTE FUNCTION notify_change('web_orders', 'id');
CREATE TRIGGER web_orders_audit AFTER INSERT OR UPDATE OR DELETE ON web_orders
    FOR EACH ROW EXECUTE FUNCTION audit_row('web_order', 'id', '');
CREATE TRIGGER web_order_items_audit AFTER INSERT OR UPDATE OR DELETE ON web_order_items
    FOR EACH ROW EXECUTE FUNCTION audit_row('web_order', 'order_id', 'position');

-- +goose Down
DROP TABLE web_order_items;
DROP TABLE web_orders;
