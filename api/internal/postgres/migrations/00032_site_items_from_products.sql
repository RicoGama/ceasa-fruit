-- +goose Up
-- O catálogo do site passa a sair do cadastro de produtos: cada item do site
-- é um produto, com o que só o site precisa (categoria no site, descrição,
-- opção Select, linha). O nome vem do produto; "name" fica como nome próprio
-- opcional para o site. Os 27 itens de exemplo da 00031 saem.
DELETE FROM site_items;
DROP INDEX site_items_name_idx;
ALTER TABLE site_items
    ADD COLUMN product_id BIGINT NOT NULL UNIQUE REFERENCES products (id),
    ALTER COLUMN name DROP NOT NULL;
COMMENT ON COLUMN site_items.name IS 'Nome no site; vazio = o nome do produto (nome, variedade e classificação)';
-- Força um envio novo (a lista mudou inteira).
UPDATE site_sync SET last_hash = NULL;

-- +goose Down
DELETE FROM site_items;
ALTER TABLE site_items DROP COLUMN product_id;
ALTER TABLE site_items ALTER COLUMN name SET NOT NULL;
CREATE UNIQUE INDEX site_items_name_idx ON site_items (lower(name));
