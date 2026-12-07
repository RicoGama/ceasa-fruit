-- +goose Up
-- Conciliação dos cartões: marcar o repasse que caiu na conta (data e valor
-- que realmente caiu), quem marcou e quando. Atrasado = passou a data
-- prevista e não foi marcado; diferença = caiu valor diferente do previsto.
ALTER TABLE card_settlements
    ADD COLUMN settled_on     DATE,
    ADD COLUMN settled_amount money_amount CHECK (settled_amount >= 0),
    ADD COLUMN settled_by     BIGINT REFERENCES users (id),
    ADD COLUMN settled_at     TIMESTAMPTZ,
    ADD COLUMN settle_notes   TEXT,
    ADD CONSTRAINT card_settlements_settled CHECK (
        (settled_on IS NULL) = (settled_amount IS NULL) AND (settled_on IS NULL) = (settled_at IS NULL));
CREATE INDEX card_settlements_pending_idx ON card_settlements (expected_on) WHERE settled_on IS NULL;

-- +goose Down
DROP INDEX card_settlements_pending_idx;
ALTER TABLE card_settlements DROP CONSTRAINT card_settlements_settled,
    DROP COLUMN settle_notes, DROP COLUMN settled_at, DROP COLUMN settled_by, DROP COLUMN settled_amount, DROP COLUMN settled_on;
