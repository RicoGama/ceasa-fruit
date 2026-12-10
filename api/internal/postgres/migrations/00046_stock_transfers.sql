-- +goose Up
-- Transferência de mercadoria entre boxes.
--
--   in_transit  enviada: o saldo já saiu dos lotes do box de origem (não está
--               disponível em lugar nenhum enquanto viaja)
--   received    conferida no destino: cada item vira um lote novo no box de
--               destino com a quantidade que chegou (o que faltou fica
--               registrado no item)
--   cancelled   cancelada antes de chegar: o saldo volta aos lotes de origem
--
-- O lote novo guarda o mesmo dia de entrada, validade, custo e entrada de
-- mercadoria do lote de origem: a cor do dia e a idade da fruta não mudam por
-- ela ter trocado de box. transferred_from_lot_id liga um ao outro.
CREATE TABLE stock_transfers (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    from_unit_id  BIGINT      NOT NULL REFERENCES units (id),
    to_unit_id    BIGINT      NOT NULL REFERENCES units (id),
    status        TEXT        NOT NULL DEFAULT 'in_transit' CHECK (status IN ('in_transit', 'received', 'cancelled')),
    notes         TEXT,
    created_by    BIGINT      REFERENCES users (id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    received_by   BIGINT      REFERENCES users (id),
    received_at   TIMESTAMPTZ,
    receive_notes TEXT,
    cancelled_by  BIGINT      REFERENCES users (id),
    cancelled_at  TIMESTAMPTZ,
    cancel_reason TEXT,
    version       INTEGER     NOT NULL DEFAULT 1,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (from_unit_id <> to_unit_id),
    CHECK ((status = 'received') = (received_at IS NOT NULL)),
    CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL))
);
CREATE INDEX stock_transfers_status_idx ON stock_transfers (status, created_at DESC);

CREATE TABLE stock_transfer_items (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    transfer_id       BIGINT          NOT NULL REFERENCES stock_transfers (id),
    position          SMALLINT        NOT NULL,
    lot_id            BIGINT          NOT NULL REFERENCES lots (id), -- de onde saiu
    quantity          quantity_amount NOT NULL CHECK (quantity > 0),  -- quanto foi
    received_quantity quantity_amount CHECK (received_quantity >= 0 AND received_quantity <= quantity), -- quanto chegou
    dest_lot_id       BIGINT          REFERENCES lots (id),           -- o lote novo no destino
    UNIQUE (transfer_id, position)
);
CREATE INDEX stock_transfer_items_transfer_idx ON stock_transfer_items (transfer_id);
CREATE INDEX stock_transfer_items_lot_idx ON stock_transfer_items (lot_id);

ALTER TABLE lots ADD COLUMN transferred_from_lot_id BIGINT REFERENCES lots (id);
-- O lote Select que mudou de box não tem a origem no box novo (a classificação
-- é desfeita no box onde foi feita).
ALTER TABLE lots DROP CONSTRAINT lots_select_parent;
ALTER TABLE lots ADD CONSTRAINT lots_select_parent
    CHECK ((line = 'select' AND (parent_lot_id IS NOT NULL OR transferred_from_lot_id IS NOT NULL))
        OR (line = 'conventional' AND parent_lot_id IS NULL));

ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements
    ADD CONSTRAINT stock_movements_kind_check CHECK (kind IN ('entry', 'sale', 'sale_return', 'loss', 'adjustment',
        'select_in', 'select_out', 'transfer_out', 'transfer_in', 'transfer_return')),
    ADD COLUMN transfer_id BIGINT REFERENCES stock_transfers (id),
    ADD CONSTRAINT stock_movements_transfer CHECK ((kind LIKE 'transfer_%') = (transfer_id IS NOT NULL));

CREATE TRIGGER stock_transfers_notify AFTER INSERT OR UPDATE OR DELETE ON stock_transfers
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'id');
CREATE TRIGGER stock_transfers_audit AFTER INSERT OR UPDATE OR DELETE ON stock_transfers
    FOR EACH ROW EXECUTE FUNCTION audit_row('stock_transfer', 'id', '');
CREATE TRIGGER stock_transfer_items_notify AFTER INSERT OR UPDATE OR DELETE ON stock_transfer_items
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'transfer_id');
CREATE TRIGGER stock_transfer_items_audit AFTER INSERT OR UPDATE OR DELETE ON stock_transfer_items
    FOR EACH ROW EXECUTE FUNCTION audit_row('stock_transfer', 'transfer_id', '');

-- +goose Down
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_transfer, DROP COLUMN transfer_id;
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_kind_check
    CHECK (kind IN ('entry', 'sale', 'sale_return', 'loss', 'adjustment', 'select_in', 'select_out'));
ALTER TABLE lots DROP CONSTRAINT lots_select_parent;
ALTER TABLE lots ADD CONSTRAINT lots_select_parent CHECK ((line = 'select') = (parent_lot_id IS NOT NULL));
ALTER TABLE lots DROP COLUMN transferred_from_lot_id;
DROP TABLE stock_transfer_items;
DROP TABLE stock_transfers;
