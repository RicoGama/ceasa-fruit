-- +goose Up
-- Faisão Select, parte 1: quais produtos podem ser Select (com a ficha de
-- critérios) e a classificação de parte de um lote como Select.
--
-- Um lote que chega (ex.: 100 caixas) entra como convencional. Na triagem,
-- quem tem a permissão "select.classify" confere os critérios da ficha e
-- classifica parte dele (ex.: 20 caixas): elas saem do lote de origem e vão
-- para o lote Select dele (um por lote de origem, com a mesma entrada,
-- fornecedor e validade: a origem continua rastreável). Desclassificar faz o
-- caminho de volta.

ALTER TABLE products
    ADD COLUMN select_eligible BOOLEAN NOT NULL DEFAULT false,
    -- Critérios conferidos na classificação (ex.: "Calibre 100 a 120").
    ADD COLUMN select_criteria TEXT[] NOT NULL DEFAULT '{}'
        CHECK (cardinality(select_criteria) <= 12);

ALTER TABLE lots
    ADD COLUMN line TEXT NOT NULL DEFAULT 'conventional' CHECK (line IN ('conventional', 'select')),
    ADD COLUMN parent_lot_id BIGINT REFERENCES lots (id),
    ADD CONSTRAINT lots_select_parent CHECK ((line = 'select') = (parent_lot_id IS NOT NULL));
-- Um lote Select por lote de origem (classificar de novo soma nele).
CREATE UNIQUE INDEX lots_select_parent_idx ON lots (parent_lot_id) WHERE parent_lot_id IS NOT NULL;
-- A venda (por enquanto só convencional) tira dos lotes convencionais.
DROP INDEX lots_available_idx;
CREATE INDEX lots_available_idx ON lots (product_id, line, expires_on, received_on, id) WHERE balance > 0;

ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements
    ADD CONSTRAINT stock_movements_kind_check
        CHECK (kind IN ('entry', 'sale', 'sale_return', 'loss', 'adjustment', 'select_in', 'select_out')),
    -- Classificação: o outro lote (origem ↔ Select).
    ADD COLUMN related_lot_id BIGINT REFERENCES lots (id),
    ADD CONSTRAINT stock_movements_related CHECK ((kind IN ('select_in', 'select_out')) = (related_lot_id IS NOT NULL));

-- Cada classificação (e desclassificação), com os critérios conferidos.
CREATE TABLE select_classifications (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    lot_id        BIGINT          NOT NULL REFERENCES lots (id), -- lote de origem
    select_lot_id BIGINT          NOT NULL REFERENCES lots (id),
    direction     TEXT            NOT NULL CHECK (direction IN ('classify', 'declassify')),
    quantity      quantity_amount NOT NULL CHECK (quantity > 0),
    criteria      TEXT[]          NOT NULL DEFAULT '{}', -- conferidos (classificar: todos os da ficha)
    notes         TEXT,
    created_by    BIGINT          REFERENCES users (id),
    created_at    TIMESTAMPTZ     NOT NULL DEFAULT now()
);
CREATE INDEX select_classifications_lot_idx ON select_classifications (lot_id, created_at);
CREATE INDEX select_classifications_select_lot_idx ON select_classifications (select_lot_id, created_at);

CREATE TRIGGER select_classifications_notify AFTER INSERT OR UPDATE OR DELETE ON select_classifications
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock', 'select_lot_id');
CREATE TRIGGER select_classifications_audit AFTER INSERT OR UPDATE OR DELETE ON select_classifications
    FOR EACH ROW EXECUTE FUNCTION audit_row('lot', 'select_lot_id', 'created_by');

INSERT INTO role_permissions (role_id, permission)
SELECT id, 'select.classify' FROM roles WHERE key = 'manager'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'select.classify';
DROP TABLE select_classifications;
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_related, DROP COLUMN related_lot_id;
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_kind_check
    CHECK (kind IN ('entry', 'sale', 'sale_return', 'loss', 'adjustment'));
DROP INDEX lots_available_idx;
CREATE INDEX lots_available_idx ON lots (product_id, expires_on, received_on, id) WHERE balance > 0;
DROP INDEX lots_select_parent_idx;
ALTER TABLE lots DROP CONSTRAINT lots_select_parent, DROP COLUMN parent_lot_id, DROP COLUMN line;
ALTER TABLE products DROP COLUMN select_criteria, DROP COLUMN select_eligible;
