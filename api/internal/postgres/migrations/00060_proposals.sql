-- +goose Up
-- Proposta de preços: a resposta do comercial a um pedido da caixa (inclusive
-- de quem ainda não é cliente e não vê preço nenhum). Cada envio é uma
-- versão; a anterior fica guardada como "substituída". A última pode ser
-- aceita (o cliente confirmou por telefone, e-mail, WhatsApp) ou perdida (com
-- o motivo). "Vencida" é a enviada que passou da validade sem resposta.
--
--   sent         enviada, esperando o cliente
--   superseded   substituída por uma versão nova
--   accepted     o cliente aceitou: a venda nasce dela
--   lost         não fechou (o pedido da caixa é descartado com o motivo)

-- O mix que a pessoa pediu no formulário do site, já com o produto do
-- cadastro, e os dados dela (para preencher a proposta e o cadastro).
ALTER TABLE inbox_orders ADD COLUMN requested JSONB;

CREATE TABLE proposals (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    inbox_order_id   BIGINT      NOT NULL REFERENCES inbox_orders (id) ON DELETE CASCADE,
    version          INTEGER     NOT NULL CHECK (version > 0),
    status           TEXT        NOT NULL DEFAULT 'sent'
                     CHECK (status IN ('sent', 'superseded', 'accepted', 'lost')),
    customer_id      BIGINT      REFERENCES customers (party_id),
    recipient_name   TEXT,
    recipient_email  TEXT,
    valid_until      DATE        NOT NULL,
    delivery_mode    TEXT        NOT NULL DEFAULT 'pickup' CHECK (delivery_mode IN ('pickup', 'delivery')),
    freight          money_amount NOT NULL DEFAULT 0 CHECK (freight >= 0),
    payment_term_id  BIGINT      REFERENCES payment_terms (id),
    notes            TEXT,
    subtotal         money_amount NOT NULL,
    total            money_amount NOT NULL,
    emailed_to       TEXT,                    -- para quem o e-mail saiu (vazio: só WhatsApp/telefone)
    lost_reason      TEXT        CHECK (lost_reason IN ('price', 'delivery', 'no_answer', 'bought_elsewhere', 'no_stock', 'other')),
    decision_note    TEXT,
    decided_by       BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    decided_at       TIMESTAMPTZ,
    created_by       BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (inbox_order_id, version),
    CHECK ((status = 'lost') = (lost_reason IS NOT NULL)),
    CHECK ((status IN ('accepted', 'lost')) = (decided_at IS NOT NULL))
);
CREATE INDEX proposals_status_idx ON proposals (status, valid_until);
-- Só uma proposta "viva" (enviada ou aceita) por pedido.
CREATE UNIQUE INDEX proposals_one_open ON proposals (inbox_order_id) WHERE status IN ('sent', 'accepted');

CREATE TABLE proposal_items (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    proposal_id  BIGINT          NOT NULL REFERENCES proposals (id) ON DELETE CASCADE,
    position     SMALLINT        NOT NULL,
    product_id   BIGINT          NOT NULL REFERENCES products (id),
    line         TEXT            NOT NULL DEFAULT 'conventional' CHECK (line IN ('conventional', 'select')),
    unit_kind    TEXT            NOT NULL CHECK (unit_kind IN ('stock', 'kg', 'packaging')),
    packaging_id BIGINT          REFERENCES product_packagings (id),
    unit_label   TEXT            NOT NULL,
    quantity     quantity_amount NOT NULL CHECK (quantity > 0),
    unit_price   money_amount    NOT NULL CHECK (unit_price >= 0),
    total        money_amount    NOT NULL,
    CHECK ((unit_kind = 'packaging') = (packaging_id IS NOT NULL)),
    UNIQUE (proposal_id, position)
);

ALTER TABLE inbox_events DROP CONSTRAINT inbox_events_kind_check;
ALTER TABLE inbox_events ADD CONSTRAINT inbox_events_kind_check
    CHECK (kind IN ('received', 'claimed', 'released', 'customer', 'note', 'converted', 'discarded', 'reopened',
                    'proposal_sent', 'proposal_accepted', 'proposal_lost'));

CREATE TRIGGER proposals_notify AFTER INSERT OR UPDATE OR DELETE ON proposals
    FOR EACH ROW EXECUTE FUNCTION notify_change('inbox', 'inbox_order_id');
CREATE TRIGGER proposals_audit AFTER INSERT OR UPDATE OR DELETE ON proposals
    FOR EACH ROW EXECUTE FUNCTION audit_row('proposal', 'id', '');

-- +goose Down
DROP TABLE proposal_items;
DROP TABLE proposals;
DELETE FROM inbox_events WHERE kind LIKE 'proposal_%';
ALTER TABLE inbox_events DROP CONSTRAINT inbox_events_kind_check;
ALTER TABLE inbox_events ADD CONSTRAINT inbox_events_kind_check
    CHECK (kind IN ('received', 'claimed', 'released', 'customer', 'note', 'converted', 'discarded', 'reopened'));
ALTER TABLE inbox_orders DROP COLUMN requested;
