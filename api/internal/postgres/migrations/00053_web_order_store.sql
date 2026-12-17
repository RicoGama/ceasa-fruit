-- +goose Up
-- Área do cliente: o cliente com várias lojas (rede) escolhe para qual loja
-- vai a cotação. O comercial vê a loja ao confirmar.
ALTER TABLE web_orders ADD COLUMN customer_store_id BIGINT REFERENCES customer_stores (id);

-- +goose Down
ALTER TABLE web_orders DROP COLUMN customer_store_id;
