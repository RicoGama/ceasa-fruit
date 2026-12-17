-- +goose Up
-- Solicitação do formulário público "Minha cotação" (quem não tem login):
-- entra na caixa de entrada com origem "site", sem pedido do site ligado. O
-- message_id ("site-lead:N") garante que a mesma solicitação não entra duas
-- vezes, mesmo que o box busque de novo.
ALTER TABLE inbox_orders DROP CONSTRAINT inbox_orders_check2;
ALTER TABLE inbox_orders ADD CONSTRAINT inbox_orders_web_order_site
    CHECK (web_order_id IS NULL OR source = 'site');
ALTER TABLE inbox_orders ADD CONSTRAINT inbox_orders_site_origin
    CHECK (source <> 'site' OR web_order_id IS NOT NULL OR message_id IS NOT NULL);

-- +goose Down
ALTER TABLE inbox_orders DROP CONSTRAINT inbox_orders_site_origin;
ALTER TABLE inbox_orders DROP CONSTRAINT inbox_orders_web_order_site;
ALTER TABLE inbox_orders ADD CONSTRAINT inbox_orders_check2
    CHECK ((source = 'site') = (web_order_id IS NOT NULL));
