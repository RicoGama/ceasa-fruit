-- +goose Up
-- Ordem dos produtos no site: manual (setas na tela), por nome, ou pelo
-- preço do dia (menor ou maior primeiro; sem preço publicado hoje, no fim).
-- Fica no registro único do site (site_sync), que já avisa a tela em tempo real.
ALTER TABLE site_sync
    ADD COLUMN sort_mode TEXT NOT NULL DEFAULT 'manual'
        CHECK (sort_mode IN ('manual', 'name', 'price_asc', 'price_desc'));

-- +goose Down
ALTER TABLE site_sync DROP COLUMN sort_mode;
