-- +goose Up
-- Caixa de entrada de pedidos: todo pedido nasce aqui, venha de onde vier
-- (e-mail do pedidos@, site, telefone, balcão, WhatsApp, foto do papel), e
-- tem uma linha do tempo até a entrega.
--
--   new          chegou e ninguém pegou ainda
--   in_progress  alguém está atendendo (assigned_to)
--   converted    virou venda (sale_id); daí em diante a linha do tempo segue
--                a venda (separada, entregue, nota)
--   discarded    não era pedido, duplicado... (com o motivo)
--
-- O pedido do site (web_orders) aparece aqui sozinho, por gatilho: a
-- confirmação e a recusa continuam no fluxo do pedido do site.
CREATE TABLE inbox_orders (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source         TEXT        NOT NULL
                   CHECK (source IN ('email', 'site', 'phone', 'counter', 'whatsapp', 'salesperson', 'other')),
    status         TEXT        NOT NULL DEFAULT 'new'
                   CHECK (status IN ('new', 'in_progress', 'converted', 'discarded')),
    customer_id    BIGINT      REFERENCES customers (party_id),
    -- Quem mandou, como chegou (o cliente pode não estar no cadastro).
    sender_name    TEXT,
    sender_email   TEXT,
    sender_phone   TEXT,
    -- E-mail encaminhado por alguém da empresa: quem encaminhou.
    forwarded_by   TEXT,
    subject        TEXT,
    body           TEXT,
    -- E-mail: o Message-ID (o mesmo e-mail nunca entra duas vezes).
    message_id     TEXT        UNIQUE,
    web_order_id   BIGINT      UNIQUE REFERENCES web_orders (id),
    sale_id        BIGINT      UNIQUE REFERENCES sales (id),
    assigned_to    BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    assigned_at    TIMESTAMPTZ,
    discard_reason TEXT,
    received_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by     BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    version        INTEGER     NOT NULL DEFAULT 1,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'converted') = (sale_id IS NOT NULL)),
    CHECK ((status = 'discarded') = (discard_reason IS NOT NULL)),
    CHECK ((source = 'site') = (web_order_id IS NOT NULL)),
    CHECK (source <> 'email' OR message_id IS NOT NULL)
);
CREATE INDEX inbox_orders_status_idx ON inbox_orders (status, received_at DESC);
CREATE INDEX inbox_orders_received_idx ON inbox_orders (received_at DESC);
CREATE INDEX inbox_orders_customer_idx ON inbox_orders (customer_id, received_at DESC);

-- Anexos: o PDF ou a planilha do e-mail, a foto do papel. Ficam no banco
-- (entram no backup junto com o resto).
CREATE TABLE inbox_attachments (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id     BIGINT      NOT NULL REFERENCES inbox_orders (id) ON DELETE CASCADE,
    filename     TEXT        NOT NULL,
    content_type TEXT        NOT NULL,
    size_bytes   INTEGER     NOT NULL CHECK (size_bytes >= 0),
    data         BYTEA       NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX inbox_attachments_order_idx ON inbox_attachments (order_id, id);

-- Linha do tempo do pedido (antes de virar venda; depois, a venda conta o resto).
CREATE TABLE inbox_events (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id   BIGINT      NOT NULL REFERENCES inbox_orders (id) ON DELETE CASCADE,
    kind       TEXT        NOT NULL
               CHECK (kind IN ('received', 'claimed', 'released', 'customer', 'note', 'converted', 'discarded', 'reopened')),
    note       TEXT,
    user_id    BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX inbox_events_order_idx ON inbox_events (order_id, id);

-- Leitura da caixa pedidos@ (uma linha só): até qual mensagem já leu e como
-- foi a última verificação.
CREATE TABLE inbox_mail_state (
    id              SMALLINT    PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    mailbox         TEXT,
    uid_validity    BIGINT,
    last_uid        BIGINT      NOT NULL DEFAULT 0,
    last_checked_at TIMESTAMPTZ,
    last_success_at TIMESTAMPTZ,
    last_error      TEXT,
    imported        INTEGER     NOT NULL DEFAULT 0
);
INSERT INTO inbox_mail_state DEFAULT VALUES;

CREATE TRIGGER inbox_orders_notify AFTER INSERT OR UPDATE OR DELETE ON inbox_orders
    FOR EACH ROW EXECUTE FUNCTION notify_change('inbox', 'id');
CREATE TRIGGER inbox_events_notify AFTER INSERT ON inbox_events
    FOR EACH ROW EXECUTE FUNCTION notify_change('inbox', 'order_id');
CREATE TRIGGER inbox_orders_audit AFTER INSERT OR UPDATE OR DELETE ON inbox_orders
    FOR EACH ROW EXECUTE FUNCTION audit_row('inbox_order', 'id', 'body');

-- Pedido do site → caixa de entrada. A confirmação (venda) e a recusa
-- acontecem no pedido do site; aqui só acompanha.
-- +goose StatementBegin
CREATE FUNCTION inbox_from_web_order() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    actor   bigint := nullif(current_setting('app.actor_id', true), '')::bigint;
    inbox   bigint;
BEGIN
    IF TG_OP = 'INSERT' THEN
        INSERT INTO inbox_orders (source, customer_id, body, web_order_id, received_at)
        VALUES ('site', NEW.customer_id, NEW.notes, NEW.id, NEW.created_at)
        RETURNING id INTO inbox;
        INSERT INTO inbox_events (order_id, kind, note) VALUES (inbox, 'received', 'Pedido pela área do cliente no site');
        RETURN NULL;
    END IF;
    IF NEW.status = OLD.status THEN
        RETURN NULL;
    END IF;
    SELECT id INTO inbox FROM inbox_orders WHERE web_order_id = NEW.id;
    IF inbox IS NULL THEN
        RETURN NULL;
    END IF;
    IF NEW.status = 'accepted' THEN
        UPDATE inbox_orders SET status = 'converted', sale_id = NEW.sale_id, discard_reason = NULL,
               assigned_to = coalesce(assigned_to, NEW.decided_by), version = version + 1, updated_at = now()
        WHERE id = inbox;
        INSERT INTO inbox_events (order_id, kind, user_id) VALUES (inbox, 'converted', coalesce(NEW.decided_by, actor));
    ELSIF NEW.status IN ('rejected', 'cancelled') THEN
        UPDATE inbox_orders
        SET status = 'discarded', sale_id = NULL, version = version + 1, updated_at = now(),
            discard_reason = CASE WHEN NEW.status = 'rejected' THEN 'Recusado: ' || NEW.reject_reason
                                  ELSE 'Cancelado pelo cliente' END
        WHERE id = inbox;
        INSERT INTO inbox_events (order_id, kind, note, user_id)
        VALUES (inbox, 'discarded',
                CASE WHEN NEW.status = 'rejected' THEN 'Recusado: ' || NEW.reject_reason ELSE 'Cancelado pelo cliente' END,
                CASE WHEN NEW.status = 'rejected' THEN coalesce(NEW.decided_by, actor) END);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER web_orders_inbox AFTER INSERT OR UPDATE OF status ON web_orders
    FOR EACH ROW EXECUTE FUNCTION inbox_from_web_order();

-- Os pedidos do site que já existem entram na caixa com a situação de hoje.
INSERT INTO inbox_orders (source, status, customer_id, body, web_order_id, sale_id, discard_reason, received_at)
SELECT 'site',
       CASE status WHEN 'pending' THEN 'new' WHEN 'accepted' THEN 'converted' ELSE 'discarded' END,
       customer_id, notes, id, sale_id,
       CASE status WHEN 'rejected' THEN 'Recusado: ' || reject_reason WHEN 'cancelled' THEN 'Cancelado pelo cliente' END,
       created_at
FROM web_orders ORDER BY id;
INSERT INTO inbox_events (order_id, kind, note, created_at)
SELECT id, 'received', 'Pedido pela área do cliente no site', received_at FROM inbox_orders;

-- A venda ganha o canal e-mail (pedido que chegou no pedidos@).
ALTER TABLE sales DROP CONSTRAINT sales_channel_check;
ALTER TABLE sales ADD CONSTRAINT sales_channel_check
    CHECK (channel IN ('counter', 'phone', 'whatsapp', 'email', 'salesperson', 'website'));

-- +goose Down
UPDATE sales SET channel = 'phone' WHERE channel = 'email';
ALTER TABLE sales DROP CONSTRAINT sales_channel_check;
ALTER TABLE sales ADD CONSTRAINT sales_channel_check
    CHECK (channel IN ('counter', 'phone', 'whatsapp', 'salesperson', 'website'));
DROP TRIGGER web_orders_inbox ON web_orders;
DROP FUNCTION inbox_from_web_order();
DROP TABLE inbox_mail_state;
DROP TABLE inbox_events;
DROP TABLE inbox_attachments;
DROP TABLE inbox_orders;
