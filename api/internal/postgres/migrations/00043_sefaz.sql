-- +goose Up
-- Etapa 5c: a conversa com a SEFAZ.
--
-- Situações da nota:
--   draft       rascunho (ainda sem número, ou com o número de uma rejeição)
--   processing  número tomado, XML assinado, na fila para a SEFAZ
--   authorized  autorizada: xml = nfeProc (a nota + o protocolo)
--   rejected    a SEFAZ recusou (o motivo em status_reason); o número fica
--               com a nota: refazer o rascunho reaproveita o mesmo número
--   denied      denegada (irregularidade do emitente ou do destinatário): o
--               número foi usado e a nota não vale
--   cancelled   cancelada na SEFAZ (evento de cancelamento)
--   inutilized  o número da nota rejeitada foi inutilizado na SEFAZ
ALTER TABLE invoices DROP CONSTRAINT invoices_status_check;
ALTER TABLE invoices
    ADD CONSTRAINT invoices_status_check CHECK (status IN
        ('draft', 'processing', 'authorized', 'rejected', 'denied', 'cancelled', 'inutilized')),
    ADD COLUMN issued_at     TIMESTAMPTZ, -- dhEmi da nota transmitida
    ADD COLUMN authorized_at TIMESTAMPTZ, -- quando a SEFAZ autorizou (dhRecbto do protocolo)
    ADD COLUMN last_error    TEXT;        -- falha passageira (SEFAZ fora do ar...): a fila tenta de novo
-- Uma nota em andamento por venda (rascunho, na fila, autorizada ou rejeitada).
DROP INDEX invoices_active_sale_idx;
CREATE UNIQUE INDEX invoices_active_sale_idx ON invoices (sale_id)
    WHERE status IN ('draft', 'processing', 'authorized', 'rejected');

-- Eventos da nota autorizada: cancelamento e carta de correção. Só os
-- registrados pela SEFAZ ficam aqui (xml = procEventoNFe, o evento assinado
-- com o retorno); os recusados voltam como erro na hora.
CREATE TABLE invoice_events (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    invoice_id BIGINT      NOT NULL REFERENCES invoices (id),
    kind       TEXT        NOT NULL CHECK (kind IN ('cancellation', 'correction')),
    seq        SMALLINT    NOT NULL CHECK (seq BETWEEN 1 AND 20), -- nSeqEvento
    text       TEXT        NOT NULL, -- justificativa ou correção
    protocol   TEXT        NOT NULL,
    xml        TEXT        NOT NULL,
    created_by BIGINT      REFERENCES users (id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (invoice_id, kind, seq)
);

-- Inutilização de números (pulados, ou de notas rejeitadas que não vão sair).
CREATE TABLE invoice_inutilizations (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    settings_id  SMALLINT    NOT NULL DEFAULT 1 REFERENCES fiscal_settings (id), -- histórico na configuração fiscal
    environment  TEXT        NOT NULL CHECK (environment IN ('homologation', 'production')),
    model        SMALLINT    NOT NULL CHECK (model IN (55, 65)),
    series       SMALLINT    NOT NULL CHECK (series BETWEEN 0 AND 999),
    first_number INTEGER     NOT NULL CHECK (first_number BETWEEN 1 AND 999999999),
    last_number  INTEGER     NOT NULL CHECK (last_number >= first_number AND last_number <= 999999999),
    reason       TEXT        NOT NULL,
    protocol     TEXT        NOT NULL,
    xml          TEXT        NOT NULL,
    created_by   BIGINT      REFERENCES users (id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX invoice_inutilizations_created_idx ON invoice_inutilizations (created_at DESC);

CREATE TRIGGER invoice_events_notify AFTER INSERT OR UPDATE OR DELETE ON invoice_events
    FOR EACH ROW EXECUTE FUNCTION notify_change('invoices', 'invoice_id');
CREATE TRIGGER invoice_events_audit AFTER INSERT OR UPDATE OR DELETE ON invoice_events
    FOR EACH ROW EXECUTE FUNCTION audit_row('invoice', 'invoice_id', 'xml');
CREATE TRIGGER invoice_inutilizations_notify AFTER INSERT OR UPDATE OR DELETE ON invoice_inutilizations
    FOR EACH ROW EXECUTE FUNCTION notify_change('fiscal', 'id');
CREATE TRIGGER invoice_inutilizations_audit AFTER INSERT OR UPDATE OR DELETE ON invoice_inutilizations
    FOR EACH ROW EXECUTE FUNCTION audit_row('fiscal_settings', 'settings_id', 'xml,settings_id');

-- +goose Down
DROP TABLE invoice_inutilizations;
DROP TABLE invoice_events;
DROP INDEX invoices_active_sale_idx;
CREATE UNIQUE INDEX invoices_active_sale_idx ON invoices (sale_id) WHERE status IN ('draft', 'authorized');
ALTER TABLE invoices DROP COLUMN last_error, DROP COLUMN authorized_at, DROP COLUMN issued_at,
    DROP CONSTRAINT invoices_status_check;
ALTER TABLE invoices ADD CONSTRAINT invoices_status_check CHECK (status IN ('draft', 'authorized', 'rejected', 'cancelled'));
