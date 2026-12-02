-- +goose Up
-- Área do cliente (portal), parte 1: o acesso.
--
-- O login do cliente é separado do login dos funcionários: outra tabela,
-- outra sessão, outro cookie e outras rotas (/portal/...). Uma sessão de
-- cliente não tem como chegar numa rota interna, e o que o cliente vê é
-- sempre filtrado pelo cliente da conta (nunca por um id que venha do
-- navegador).

-- Quem do cliente pode entrar (um mercado pode ter vários compradores).
-- password_hash vazio = convidado, ainda não criou a senha.
CREATE TABLE portal_accounts (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id   BIGINT      NOT NULL REFERENCES customers (party_id) ON DELETE CASCADE,
    name          TEXT        NOT NULL,
    email         TEXT        NOT NULL UNIQUE CHECK (email = lower(email)),
    password_hash TEXT,
    active        BOOLEAN     NOT NULL DEFAULT TRUE,
    invited_at    TIMESTAMPTZ,
    invited_by    BIGINT      REFERENCES users (id) ON DELETE SET NULL,
    last_login_at TIMESTAMPTZ,
    version       INTEGER     NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX portal_accounts_customer_idx ON portal_accounts (customer_id);

-- Sessões do portal: como as dos funcionários, só o hash do token.
CREATE TABLE portal_sessions (
    token_hash    BYTEA       PRIMARY KEY,
    account_id    BIGINT      NOT NULL REFERENCES portal_accounts (id) ON DELETE CASCADE,
    access_log_id BIGINT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at    TIMESTAMPTZ NOT NULL
);
CREATE INDEX portal_sessions_account_idx ON portal_sessions (account_id);

-- Links de convite (criar a senha) e de "esqueci a senha". Só o hash.
CREATE TABLE portal_password_tokens (
    token_hash BYTEA       PRIMARY KEY,
    account_id BIGINT      NOT NULL REFERENCES portal_accounts (id) ON DELETE CASCADE,
    kind       TEXT        NOT NULL CHECK (kind IN ('invite', 'reset')),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX portal_password_tokens_account_idx ON portal_password_tokens (account_id);

-- Registro de acessos: as entradas do portal também ficam lá (com a área),
-- e o limite de tentativas vale igual.
ALTER TABLE access_log
    ADD COLUMN area TEXT NOT NULL DEFAULT 'staff' CHECK (area IN ('staff', 'portal')),
    ADD COLUMN portal_account_id BIGINT REFERENCES portal_accounts (id) ON DELETE SET NULL;
ALTER TABLE portal_sessions ADD CONSTRAINT portal_sessions_access_log_fk
    FOREIGN KEY (access_log_id) REFERENCES access_log (id) ON DELETE SET NULL;

-- Histórico de alterações: quem mudou pela área do cliente.
ALTER TABLE audit_log ADD COLUMN actor_portal_account_id BIGINT;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_row() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    entity_type text   := TG_ARGV[0];
    id_col      text   := TG_ARGV[1];
    ignored     text[] := ARRAY['created_at', 'updated_at', 'version']
                          || coalesce(string_to_array(nullif(TG_ARGV[2], ''), ','), '{}');
    old_j       jsonb;
    new_j       jsonb;
    row_j       jsonb;
    changes     jsonb;
BEGIN
    IF TG_OP <> 'INSERT' THEN old_j := to_jsonb(OLD) - ignored; END IF;
    IF TG_OP <> 'DELETE' THEN new_j := to_jsonb(NEW) - ignored; END IF;

    IF TG_OP = 'UPDATE' THEN
        SELECT jsonb_object_agg(k, jsonb_build_array(old_j -> k, new_j -> k))
        INTO changes
        FROM jsonb_object_keys(new_j) AS k
        WHERE (old_j -> k) IS DISTINCT FROM (new_j -> k);
        IF changes IS NULL THEN
            RETURN NULL;
        END IF;
        row_j := new_j;
    ELSIF TG_OP = 'INSERT' THEN
        changes := jsonb_strip_nulls(new_j);
        row_j := new_j;
    ELSE
        changes := jsonb_strip_nulls(old_j);
        row_j := old_j;
    END IF;

    INSERT INTO audit_log (actor_user_id, actor_portal_account_id, entity_type, entity_id, table_name, row_id, action, changes)
    VALUES (
        nullif(current_setting('app.actor_id', true), '')::bigint,
        nullif(current_setting('app.portal_actor_id', true), '')::bigint,
        entity_type,
        (to_jsonb(CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END) ->> id_col)::bigint,
        TG_TABLE_NAME,
        (row_j ->> 'id')::bigint,
        left(TG_OP, 1),
        changes
    );
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- A conta entra no histórico do cliente (sem a senha nem a hora do login).
CREATE TRIGGER portal_accounts_notify AFTER INSERT OR UPDATE OR DELETE ON portal_accounts
    FOR EACH ROW EXECUTE FUNCTION notify_change('customers', 'customer_id');
CREATE TRIGGER portal_accounts_audit AFTER INSERT OR UPDATE OR DELETE ON portal_accounts
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'customer_id', 'password_hash,last_login_at,invited_at,invited_by');

-- +goose Down
DROP TRIGGER portal_accounts_audit ON portal_accounts;
DROP TRIGGER portal_accounts_notify ON portal_accounts;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_row() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    entity_type text   := TG_ARGV[0];
    id_col      text   := TG_ARGV[1];
    ignored     text[] := ARRAY['created_at', 'updated_at', 'version']
                          || coalesce(string_to_array(nullif(TG_ARGV[2], ''), ','), '{}');
    old_j       jsonb;
    new_j       jsonb;
    row_j       jsonb;
    changes     jsonb;
BEGIN
    IF TG_OP <> 'INSERT' THEN old_j := to_jsonb(OLD) - ignored; END IF;
    IF TG_OP <> 'DELETE' THEN new_j := to_jsonb(NEW) - ignored; END IF;
    IF TG_OP = 'UPDATE' THEN
        SELECT jsonb_object_agg(k, jsonb_build_array(old_j -> k, new_j -> k))
        INTO changes
        FROM jsonb_object_keys(new_j) AS k
        WHERE (old_j -> k) IS DISTINCT FROM (new_j -> k);
        IF changes IS NULL THEN
            RETURN NULL;
        END IF;
        row_j := new_j;
    ELSIF TG_OP = 'INSERT' THEN
        changes := jsonb_strip_nulls(new_j);
        row_j := new_j;
    ELSE
        changes := jsonb_strip_nulls(old_j);
        row_j := old_j;
    END IF;
    INSERT INTO audit_log (actor_user_id, entity_type, entity_id, table_name, row_id, action, changes)
    VALUES (
        nullif(current_setting('app.actor_id', true), '')::bigint,
        entity_type,
        (to_jsonb(CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END) ->> id_col)::bigint,
        TG_TABLE_NAME,
        (row_j ->> 'id')::bigint,
        left(TG_OP, 1),
        changes
    );
    RETURN NULL;
END
$$;
-- +goose StatementEnd
ALTER TABLE audit_log DROP COLUMN actor_portal_account_id;
ALTER TABLE access_log DROP COLUMN portal_account_id, DROP COLUMN area;
DROP TABLE portal_password_tokens;
DROP TABLE portal_sessions;
DROP TABLE portal_accounts;
