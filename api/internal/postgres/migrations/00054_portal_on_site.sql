-- +goose Up
-- Área do cliente no site (VPS). O box nunca recebe conexão de fora: ele
-- envia à VPS as contas, os preços de cada cliente e os pedidos dele, busca
-- as cotações que os clientes mandaram e devolve a resposta.
--   * web_orders.portal_quote_id: a cotação na VPS que virou este pedido do
--     site (não entra duas vezes);
--   * web_orders.portal_pushed_status: a situação que a VPS já sabe;
--   * portal_sync_customers: o que já foi enviado de cada cliente (o resumo).
-- Preço não aparece no site público: sai a ordem do catálogo pelo preço do dia.
ALTER TABLE web_orders
    ADD COLUMN portal_quote_id      TEXT UNIQUE CHECK (char_length(portal_quote_id) BETWEEN 1 AND 64),
    ADD COLUMN portal_pushed_status TEXT;

CREATE TABLE portal_sync_customers (
    customer_id BIGINT      PRIMARY KEY REFERENCES customers (party_id) ON DELETE CASCADE,
    hash        TEXT        NOT NULL,
    pushed_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE portal_sync (
    id              BOOLEAN     PRIMARY KEY DEFAULT true CHECK (id),
    accounts_hash   TEXT,
    last_success_at TIMESTAMPTZ,
    last_error      TEXT,
    last_error_at   TIMESTAMPTZ
);
INSERT INTO portal_sync DEFAULT VALUES;

UPDATE site_sync SET sort_mode = 'manual' WHERE sort_mode IN ('price_asc', 'price_desc');
ALTER TABLE site_sync DROP CONSTRAINT IF EXISTS site_sync_sort_mode_check;
ALTER TABLE site_sync ADD CONSTRAINT site_sync_sort_mode_check CHECK (sort_mode IN ('manual', 'name'));

-- +goose Down
ALTER TABLE site_sync DROP CONSTRAINT site_sync_sort_mode_check;
ALTER TABLE site_sync ADD CONSTRAINT site_sync_sort_mode_check CHECK (sort_mode IN ('manual', 'name', 'price_asc', 'price_desc'));
DROP TABLE portal_sync;
DROP TABLE portal_sync_customers;
ALTER TABLE web_orders DROP COLUMN portal_pushed_status, DROP COLUMN portal_quote_id;
