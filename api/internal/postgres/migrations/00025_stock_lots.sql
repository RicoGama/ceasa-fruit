-- +goose Up
-- Estoque por lote (vendas, etapa 4).
--
-- O lote é uma linha de uma entrada de mercadoria: um produto, de um
-- fornecedor, recebido num dia. Ele sabe quanto chegou, quanto ainda tem,
-- onde está, de quem é (compra direta ou consignação) e quando vence (a
-- validade do produto conta da entrada). Cada mudança no saldo é uma
-- movimentação; o saldo nunca fica negativo.

-- Validade de cada produto (alface 2 dias, tomate 5...): quando o lote fica crítico.
ALTER TABLE products ADD COLUMN shelf_life_days SMALLINT CHECK (shelf_life_days BETWEEN 1 AND 365);

CREATE TABLE stock_entries (
    id                     BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    supplier_id            BIGINT       NOT NULL REFERENCES suppliers (party_id),
    received_on            DATE         NOT NULL,
    purchase_mode          TEXT         NOT NULL CHECK (purchase_mode IN ('direct', 'consignment')),
    consignment_commission percent_rate CHECK (consignment_commission BETWEEN 0 AND 100),
    document_number        TEXT,        -- nota ou romaneio do fornecedor
    notes                  TEXT,
    created_by             BIGINT       REFERENCES users (id),
    created_at             TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CHECK ((purchase_mode = 'consignment') = (consignment_commission IS NOT NULL))
);
CREATE INDEX stock_entries_received_idx ON stock_entries (received_on DESC);

CREATE TABLE lots (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    entry_id    BIGINT          NOT NULL REFERENCES stock_entries (id),
    product_id  BIGINT          NOT NULL REFERENCES products (id),
    location_id BIGINT          NOT NULL REFERENCES stock_locations (id),
    received_on DATE            NOT NULL, -- igual ao da entrada; aqui para ordenar sem juntar
    expires_on  DATE,                     -- entrada + validade do produto (vazio = sem validade)
    quantity    quantity_amount NOT NULL CHECK (quantity > 0),  -- quanto chegou
    balance     quantity_amount NOT NULL CHECK (balance >= 0),  -- quanto ainda tem
    weight_kg   quantity_amount CHECK (weight_kg > 0),          -- peso total recebido
    unit_cost   money_amount    CHECK (unit_cost >= 0),         -- custo por unidade (compra direta)
    notes       TEXT,
    version     INTEGER         NOT NULL DEFAULT 1,
    created_at  TIMESTAMPTZ     NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ     NOT NULL DEFAULT now()
);
-- Os lotes com saldo de um produto, do que vence antes para o que vence depois.
CREATE INDEX lots_available_idx ON lots (product_id, expires_on, received_on, id) WHERE balance > 0;
CREATE INDEX lots_entry_idx ON lots (entry_id);

CREATE TABLE stock_movements (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lot_id       BIGINT          NOT NULL REFERENCES lots (id),
    kind         TEXT            NOT NULL CHECK (kind IN ('entry', 'sale', 'sale_return', 'loss', 'adjustment')),
    quantity     quantity_amount NOT NULL CHECK (quantity <> 0), -- entra (+) ou sai (−)
    reason       TEXT CHECK (reason IN ('damaged', 'overripe', 'rotten', 'temperature', 'other')),
    sale_id      BIGINT          REFERENCES sales (id),
    notes        TEXT,
    created_by   BIGINT          REFERENCES users (id),
    created_at   TIMESTAMPTZ     NOT NULL DEFAULT now(),
    CHECK ((kind = 'loss') = (reason IS NOT NULL)),
    CHECK (kind NOT IN ('sale', 'sale_return') OR sale_id IS NOT NULL)
);
CREATE INDEX stock_movements_lot_idx ON stock_movements (lot_id, created_at);

-- De que lote saiu cada item da venda (pode ser mais de um).
CREATE TABLE sale_item_lots (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sale_item_id BIGINT          NOT NULL REFERENCES sale_items (id),
    lot_id       BIGINT          NOT NULL REFERENCES lots (id),
    quantity     quantity_amount NOT NULL CHECK (quantity > 0)
);
CREATE INDEX sale_item_lots_item_idx ON sale_item_lots (sale_item_id);
CREATE INDEX sale_item_lots_lot_idx ON sale_item_lots (lot_id);

-- Tempo real e histórico.
CREATE TRIGGER lots_notify AFTER INSERT OR UPDATE OR DELETE ON lots
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'id');
CREATE TRIGGER lots_audit AFTER INSERT OR UPDATE OR DELETE ON lots
    FOR EACH ROW EXECUTE FUNCTION audit_row('lot', 'id', 'balance');
CREATE TRIGGER stock_entries_notify AFTER INSERT OR UPDATE OR DELETE ON stock_entries
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'id');
CREATE TRIGGER stock_entries_audit AFTER INSERT OR UPDATE OR DELETE ON stock_entries
    FOR EACH ROW EXECUTE FUNCTION audit_row('stock_entry', 'id', '');
CREATE TRIGGER stock_movements_audit AFTER INSERT OR UPDATE OR DELETE ON stock_movements
    FOR EACH ROW EXECUTE FUNCTION audit_row('lot', 'lot_id', '');
CREATE TRIGGER sale_item_lots_notify AFTER INSERT OR UPDATE OR DELETE ON sale_item_lots
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES
    ('manager', 'stock.view'), ('manager', 'stock.edit'),
    ('checker', 'stock.view'), ('checker', 'stock.edit'),
    ('seller',  'stock.view'),
    ('finance', 'stock.view')
) AS p (role_key, permission) ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission IN ('stock.view', 'stock.edit');
DROP TABLE sale_item_lots;
DROP TABLE stock_movements;
DROP TABLE lots;
DROP TABLE stock_entries;
ALTER TABLE products DROP COLUMN shelf_life_days;
