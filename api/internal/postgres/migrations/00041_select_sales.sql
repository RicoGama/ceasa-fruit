-- +goose Up
-- Faisão Select, parte 2: preço do dia próprio da linha Select e o item
-- Select na venda. O item Select só sai de lote Select (e o convencional, só
-- de lote convencional): uma caixa Select nunca sai pelo preço normal.
ALTER TABLE daily_prices
    ADD COLUMN line TEXT NOT NULL DEFAULT 'conventional' CHECK (line IN ('conventional', 'select'));
DROP INDEX daily_prices_unique_idx;
CREATE UNIQUE INDEX daily_prices_unique_idx
    ON daily_prices (product_id, line, unit_kind, coalesce(packaging_id, 0), price_date);

ALTER TABLE sale_items
    ADD COLUMN line TEXT NOT NULL DEFAULT 'conventional' CHECK (line IN ('conventional', 'select'));

-- +goose Down
ALTER TABLE sale_items DROP COLUMN line;
DELETE FROM daily_prices WHERE line = 'select';
DROP INDEX daily_prices_unique_idx;
CREATE UNIQUE INDEX daily_prices_unique_idx
    ON daily_prices (product_id, unit_kind, coalesce(packaging_id, 0), price_date);
ALTER TABLE daily_prices DROP COLUMN line;
