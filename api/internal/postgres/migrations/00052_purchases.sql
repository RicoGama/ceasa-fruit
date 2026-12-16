-- +goose Up
-- Compras: o pedido ao fornecedor (o que se pediu, para quando, para qual box)
-- e o que já chegou. A mercadoria chega pela entrada de mercadoria de sempre,
-- ligada ao pedido: cada lote aponta para a linha do pedido, e o recebido de
-- cada linha é a soma dos lotes. A situação sai daí: aberto (nada chegou),
-- parcial, recebido (tudo chegou). "Fechar com pendência" encerra o que o
-- fornecedor não vai mais mandar; cancelar, o pedido que não vale mais.

CREATE TABLE purchase_orders (
    id                     BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    supplier_id            BIGINT       NOT NULL REFERENCES suppliers (party_id),
    unit_id                BIGINT       NOT NULL REFERENCES units (id),       -- o box que recebe
    expected_on            DATE,                                             -- quando o fornecedor entrega
    purchase_mode          TEXT         NOT NULL CHECK (purchase_mode IN ('direct', 'consignment')),
    consignment_commission percent_rate CHECK (consignment_commission BETWEEN 0 AND 100),
    notes                  TEXT         CHECK (char_length(notes) <= 1000),
    closed_at              TIMESTAMPTZ,                                      -- fechado com pendência ou cancelado
    closed_reason          TEXT         CHECK (char_length(closed_reason) BETWEEN 1 AND 300),
    cancelled              BOOLEAN      NOT NULL DEFAULT false,
    created_by             BIGINT       REFERENCES users (id),
    version                INTEGER      NOT NULL DEFAULT 1,
    created_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CHECK ((purchase_mode = 'consignment') = (consignment_commission IS NOT NULL)),
    CHECK ((closed_at IS NULL) = (closed_reason IS NULL)),
    CHECK (NOT cancelled OR closed_at IS NOT NULL)
);
CREATE INDEX purchase_orders_open_idx ON purchase_orders (unit_id, expected_on) WHERE closed_at IS NULL;
CREATE INDEX purchase_orders_supplier_idx ON purchase_orders (supplier_id, created_at DESC);

CREATE TABLE purchase_order_lines (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id   BIGINT          NOT NULL REFERENCES purchase_orders (id) ON DELETE CASCADE,
    position   SMALLINT        NOT NULL,
    product_id BIGINT          NOT NULL REFERENCES products (id),
    quantity   quantity_amount NOT NULL CHECK (quantity > 0), -- em unidades de estoque (caixas...)
    unit_cost  money_amount    CHECK (unit_cost >= 0),        -- combinado (compra direta)
    notes      TEXT            CHECK (char_length(notes) <= 300),
    UNIQUE (order_id, position)
);
CREATE INDEX purchase_order_lines_order_idx ON purchase_order_lines (order_id, position);
CREATE INDEX purchase_order_lines_product_idx ON purchase_order_lines (product_id);

-- A entrada (e cada lote) sabe de qual pedido veio.
ALTER TABLE stock_entries ADD COLUMN purchase_order_id BIGINT REFERENCES purchase_orders (id);
ALTER TABLE lots ADD COLUMN purchase_order_line_id BIGINT REFERENCES purchase_order_lines (id);
CREATE INDEX lots_po_line_idx ON lots (purchase_order_line_id) WHERE purchase_order_line_id IS NOT NULL;
CREATE INDEX stock_entries_po_idx ON stock_entries (purchase_order_id) WHERE purchase_order_id IS NOT NULL;

-- Tempo real e histórico.
CREATE TRIGGER purchase_orders_notify AFTER INSERT OR UPDATE OR DELETE ON purchase_orders
    FOR EACH ROW EXECUTE FUNCTION notify_change('purchases', 'id');
CREATE TRIGGER purchase_order_lines_notify AFTER INSERT OR UPDATE OR DELETE ON purchase_order_lines
    FOR EACH ROW EXECUTE FUNCTION notify_change('purchases', 'order_id');
CREATE TRIGGER purchase_orders_audit AFTER INSERT OR UPDATE OR DELETE ON purchase_orders
    FOR EACH ROW EXECUTE FUNCTION audit_row('purchase_order', 'id', '');
CREATE TRIGGER purchase_order_lines_audit AFTER INSERT OR UPDATE OR DELETE ON purchase_order_lines
    FOR EACH ROW EXECUTE FUNCTION audit_row('purchase_order', 'order_id', '');

-- Qualidade do lote (00051): o tempo real cobre também alterar e apagar.
DROP TRIGGER lot_events_notify ON lot_events;
CREATE TRIGGER lot_events_notify AFTER INSERT OR UPDATE OR DELETE ON lot_events
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');
DROP TRIGGER lot_photos_notify ON lot_photos;
CREATE TRIGGER lot_photos_notify AFTER INSERT OR UPDATE OR DELETE ON lot_photos
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');

-- Quem compra: o gerente pede; o conferente vê o que vai chegar.
INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES
    ('manager', 'purchases.view'), ('manager', 'purchases.edit'),
    ('checker', 'purchases.view'),
    ('finance', 'purchases.view')
) AS p (role_key, permission) ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TRIGGER lot_photos_notify ON lot_photos;
CREATE TRIGGER lot_photos_notify AFTER INSERT OR DELETE ON lot_photos
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');
DROP TRIGGER lot_events_notify ON lot_events;
CREATE TRIGGER lot_events_notify AFTER INSERT ON lot_events
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');
DELETE FROM role_permissions WHERE permission IN ('purchases.view', 'purchases.edit');
DROP INDEX stock_entries_po_idx;
DROP INDEX lots_po_line_idx;
ALTER TABLE lots DROP COLUMN purchase_order_line_id;
ALTER TABLE stock_entries DROP COLUMN purchase_order_id;
DROP TABLE purchase_order_lines;
DROP TABLE purchase_orders;
