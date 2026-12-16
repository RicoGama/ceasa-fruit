-- +goose Up
-- O frete sai de um dos boxes (o caminhão pode sair de outro box que não o
-- da venda). Vazio = o box da venda.
ALTER TABLE sales ADD COLUMN freight_from_unit_id BIGINT REFERENCES units (id);

-- +goose Down
ALTER TABLE sales DROP COLUMN freight_from_unit_id;
