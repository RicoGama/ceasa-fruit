-- +goose Up
-- Faisão Select, parte 3: o cliente pede Select pela área do cliente (o item
-- do pedido guarda a linha) e o site mostra se o Select está disponível.
ALTER TABLE web_order_items
    ADD COLUMN line TEXT NOT NULL DEFAULT 'conventional' CHECK (line IN ('conventional', 'select'));

-- +goose Down
ALTER TABLE web_order_items DROP COLUMN line;
