-- +goose Up
-- Pedido de acesso à área do cliente feito no site (quem ainda não tem
-- login). Nada é liberado sozinho: pode ser um concorrente querendo ver os
-- preços. O box busca o pedido, confere se o CPF/CNPJ já está no cadastro
-- (party_id / customer_id) e o comercial decide:
--   pending   esperando alguém olhar
--   approved  liberado: o cliente (novo ou o que já existia) e o acesso
--             foram criados, e o convite saiu por e-mail
--   rejected  recusado (o motivo fica só aqui; a pessoa recebe um aviso
--             genérico)
CREATE TABLE portal_signups (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    site_id        TEXT        NOT NULL UNIQUE,
    person_type    TEXT        NOT NULL CHECK (person_type IN ('individual', 'company')),
    document       TEXT        NOT NULL,
    legal_name     TEXT        NOT NULL,
    trade_name     TEXT,
    contact_name   TEXT        NOT NULL,
    email          TEXT        NOT NULL CHECK (email = lower(email)),
    phone          TEXT,
    city           TEXT,
    business_type  TEXT,
    message        TEXT,
    -- O que o box achou ao receber: a pessoa com este CPF/CNPJ (pode ser só
    -- fornecedor) e, se já for cliente, o cliente.
    party_id       BIGINT      REFERENCES parties (id) ON DELETE SET NULL,
    customer_id    BIGINT      REFERENCES customers (party_id) ON DELETE SET NULL,
    status         TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    account_id     BIGINT      REFERENCES portal_accounts (id) ON DELETE SET NULL,
    reject_reason  TEXT,
    decided_by     BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    decided_at     TIMESTAMPTZ,
    requested_at   TIMESTAMPTZ NOT NULL,
    version        INTEGER     NOT NULL DEFAULT 1,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'rejected') = (reject_reason IS NOT NULL)),
    CHECK ((status = 'pending') = (decided_at IS NULL))
);
CREATE INDEX portal_signups_status_idx ON portal_signups (status, requested_at DESC);
CREATE INDEX portal_signups_document_idx ON portal_signups (document);

CREATE TRIGGER portal_signups_notify AFTER INSERT OR UPDATE OR DELETE ON portal_signups
    FOR EACH ROW EXECUTE FUNCTION notify_change('customers', 'id');
CREATE TRIGGER portal_signups_audit AFTER INSERT OR UPDATE OR DELETE ON portal_signups
    FOR EACH ROW EXECUTE FUNCTION audit_row('portal_signup', 'id', '');

-- +goose Down
DROP TABLE portal_signups;
