-- +goose Up
-- Qualidade do estoque:
--   * lote em avaliação: fica fora da venda e da transferência até alguém
--     liberar (com o motivo de cada lado);
--   * prioridade de saída: "este lote sai antes" pela condição da fruta, na
--     frente da ordem normal (o que vence primeiro);
--   * fotos do lote (recebimento, avaliação), tiradas pelo celular;
--   * pedido com falta: a venda confirmada cujo produto não tem saldo vai
--     para a fila; "aguardar reposição" fica registrado na venda.
-- A fila é calculada na hora (saldo livre × pedidos em ordem de entrega):
-- chegou mercadoria, o pedido sai da fila sozinho.

ALTER TABLE lots
    ADD COLUMN hold_reason     TEXT        CHECK (char_length(hold_reason) BETWEEN 1 AND 300),
    ADD COLUMN held_at         TIMESTAMPTZ,
    ADD COLUMN held_by         BIGINT      REFERENCES users (id),
    ADD COLUMN priority_reason TEXT        CHECK (char_length(priority_reason) BETWEEN 1 AND 300),
    ADD COLUMN priority_at     TIMESTAMPTZ,
    ADD CONSTRAINT lots_hold_check CHECK ((hold_reason IS NULL) = (held_at IS NULL)),
    ADD CONSTRAINT lots_priority_check CHECK ((priority_reason IS NULL) = (priority_at IS NULL));
CREATE INDEX lots_held_idx ON lots (held_at) WHERE hold_reason IS NOT NULL AND balance > 0;

-- O que aconteceu com o lote além do saldo (o saldo fica em stock_movements).
CREATE TABLE lot_events (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lot_id     BIGINT      NOT NULL REFERENCES lots (id),
    kind       TEXT        NOT NULL CHECK (kind IN ('hold', 'release', 'priority_on', 'priority_off', 'photo_added', 'photo_removed')),
    notes      TEXT,
    created_by BIGINT      REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX lot_events_lot_idx ON lot_events (lot_id, created_at);

CREATE TABLE lot_photos (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lot_id       BIGINT      NOT NULL REFERENCES lots (id),
    content_type TEXT        NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    size_bytes   INTEGER     NOT NULL CHECK (size_bytes BETWEEN 1 AND 10485760),
    data         BYTEA       NOT NULL,
    caption      TEXT        CHECK (char_length(caption) BETWEEN 1 AND 200),
    created_by   BIGINT      REFERENCES users (id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX lot_photos_lot_idx ON lot_photos (lot_id, id);

-- "Aguardar reposição": o comercial viu a falta e decidiu esperar.
ALTER TABLE sales
    ADD COLUMN shortage_ack_at   TIMESTAMPTZ,
    ADD COLUMN shortage_ack_by   BIGINT REFERENCES users (id),
    ADD COLUMN shortage_ack_note TEXT CHECK (char_length(shortage_ack_note) BETWEEN 1 AND 300),
    ADD CONSTRAINT sales_shortage_ack_check CHECK ((shortage_ack_at IS NULL) = (shortage_ack_by IS NULL));

-- Tempo real e histórico.
CREATE TRIGGER lot_events_notify AFTER INSERT ON lot_events
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');
CREATE TRIGGER lot_photos_notify AFTER INSERT OR DELETE ON lot_photos
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'lot_id');

-- +goose Down
ALTER TABLE sales DROP CONSTRAINT sales_shortage_ack_check,
    DROP COLUMN shortage_ack_note, DROP COLUMN shortage_ack_by, DROP COLUMN shortage_ack_at;
DROP TABLE lot_photos;
DROP TABLE lot_events;
DROP INDEX lots_held_idx;
ALTER TABLE lots DROP CONSTRAINT lots_priority_check, DROP CONSTRAINT lots_hold_check,
    DROP COLUMN priority_at, DROP COLUMN priority_reason, DROP COLUMN held_by, DROP COLUMN held_at, DROP COLUMN hold_reason;
