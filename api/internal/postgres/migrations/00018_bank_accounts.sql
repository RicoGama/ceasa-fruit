-- Contas bancárias: da empresa (receber, boleto, pagar) e das pessoas
-- (fornecedor para receber pagamento, cliente para devolução).
--
-- Antes ficava uma conta só por pessoa, com o banco digitado à mão
-- ("001 - Banco do Brasil"). Agora:
--   - várias contas por dono, uma marcada como principal;
--   - o banco vem da lista do Banco Central (financial_institutions);
--   - na conta da empresa, os dados de cobrança (emite boleto, carteira,
--     convênio).
--
-- Dono: party_id (fornecedor/cliente) OU company_id (a empresa), nunca os dois.
--
-- Conversão: as contas que já estavam nas pessoas vêm para cá. Quando o banco
-- digitado é reconhecido (pelo número, ou pelo nome igual ao da lista), já
-- fica ligado ao banco; senão, o texto fica em legacy_bank e a tela pede para
-- escolher o banco certo.

-- +goose Up
CREATE TABLE bank_accounts (
    id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    party_id         BIGINT      REFERENCES parties (id) ON DELETE CASCADE,
    company_id       SMALLINT    REFERENCES company (id) ON DELETE CASCADE,
    ispb             CHAR(8)     REFERENCES financial_institutions (ispb),
    legacy_bank      TEXT,                     -- banco digitado antes da lista, a conferir
    branch           VARCHAR(5)  CHECK (branch ~ '^[0-9]{1,5}$'),            -- agência
    branch_digit     VARCHAR(1)  CHECK (branch_digit ~ '^[0-9X]$'),
    number           VARCHAR(20) CHECK (number ~ '^[0-9]{1,20}$'),           -- conta
    number_digit     VARCHAR(2)  CHECK (number_digit ~ '^[0-9X]{1,2}$'),
    account_type     TEXT        NOT NULL DEFAULT 'checking' CHECK (account_type IN ('checking', 'savings', 'payment')),
    holder_name      TEXT,                     -- titular, quando não é o próprio dono
    holder_document  VARCHAR(14),
    label            TEXT,                     -- apelido: "Conta da cobrança"
    is_default       BOOLEAN     NOT NULL DEFAULT false,
    position         SMALLINT    NOT NULL DEFAULT 0,
    -- Só na conta da empresa: cobrança por boleto.
    issues_boleto    BOOLEAN     NOT NULL DEFAULT false,
    boleto_wallet    TEXT,                     -- carteira
    boleto_agreement TEXT,                     -- convênio / código do beneficiário
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((party_id IS NULL) <> (company_id IS NULL)),
    CHECK (ispb IS NOT NULL OR legacy_bank IS NOT NULL),
    CHECK (company_id IS NOT NULL OR (NOT issues_boleto AND boleto_wallet IS NULL AND boleto_agreement IS NULL))
);
CREATE INDEX bank_accounts_party_idx ON bank_accounts (party_id, position);
-- No máximo uma principal por dono.
CREATE UNIQUE INDEX bank_accounts_one_default_party ON bank_accounts (party_id) WHERE is_default AND party_id IS NOT NULL;
CREATE UNIQUE INDEX bank_accounts_one_default_company ON bank_accounts (company_id) WHERE is_default AND company_id IS NOT NULL;

-- Tempo real: conta de pessoa avisa o fornecedor/cliente; da empresa, a empresa.
-- +goose StatementBegin
CREATE FUNCTION notify_bank_account_change() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    r bank_accounts;
BEGIN
    IF TG_OP = 'DELETE' THEN r := OLD; ELSE r := NEW; END IF;
    IF r.party_id IS NULL THEN
        PERFORM pg_notify('app_events', json_build_object('topic', 'company', 'id', r.company_id)::text);
        RETURN NULL;
    END IF;
    IF EXISTS (SELECT 1 FROM suppliers WHERE party_id = r.party_id) THEN
        PERFORM pg_notify('app_events', json_build_object('topic', 'suppliers', 'id', r.party_id)::text);
    END IF;
    IF EXISTS (SELECT 1 FROM customers WHERE party_id = r.party_id) THEN
        PERFORM pg_notify('app_events', json_build_object('topic', 'customers', 'id', r.party_id)::text);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER bank_accounts_notify AFTER INSERT OR UPDATE OR DELETE ON bank_accounts
    FOR EACH ROW EXECUTE FUNCTION notify_bank_account_change();

-- Histórico: no da pessoa ou no da empresa, conforme o dono.
CREATE TRIGGER bank_accounts_audit_party AFTER INSERT OR UPDATE ON bank_accounts
    FOR EACH ROW WHEN (NEW.party_id IS NOT NULL) EXECUTE FUNCTION audit_row('party', 'party_id', 'position');
CREATE TRIGGER bank_accounts_audit_party_delete AFTER DELETE ON bank_accounts
    FOR EACH ROW WHEN (OLD.party_id IS NOT NULL) EXECUTE FUNCTION audit_row('party', 'party_id', 'position');
CREATE TRIGGER bank_accounts_audit_company AFTER INSERT OR UPDATE ON bank_accounts
    FOR EACH ROW WHEN (NEW.company_id IS NOT NULL) EXECUTE FUNCTION audit_row('company', 'company_id', 'position');
CREATE TRIGGER bank_accounts_audit_company_delete AFTER DELETE ON bank_accounts
    FOR EACH ROW WHEN (OLD.company_id IS NOT NULL) EXECUTE FUNCTION audit_row('company', 'company_id', 'position');

-- --- Conversão das contas que estavam nas pessoas ------------------------------------
INSERT INTO bank_accounts (party_id, ispb, legacy_bank, branch, branch_digit, number, number_digit,
                           account_type, holder_name, holder_document, is_default, label)
SELECT p.id,
       fi.ispb,
       CASE WHEN fi.ispb IS NULL THEN coalesce(nullif(trim(p.bank), ''), '(banco não informado)') END,
       -- Agência com mais de 5 dígitos não é cortada: fica vazia e o valor
       -- original vai no apelido, para alguém conferir.
       CASE WHEN length(substring(br.clean FROM '^([0-9]+)')) <= 5 THEN substring(br.clean FROM '^([0-9]+)') END,
       substring(br.clean FROM '-([0-9X])$'),
       CASE WHEN length(substring(ac.clean FROM '^([0-9]+)')) <= 20 THEN substring(ac.clean FROM '^([0-9]+)') END,
       substring(ac.clean FROM '-([0-9X]{1,2})$'),
       coalesce(p.bank_account_type, 'checking'),
       p.bank_account_holder,
       p.bank_account_holder_document,
       true,
       CASE WHEN length(substring(br.clean FROM '^([0-9]+)')) > 5 OR length(substring(ac.clean FROM '^([0-9]+)')) > 20
            THEN 'Conferir: agência ' || coalesce(p.bank_branch, '') || ', conta ' || coalesce(p.bank_account, '') END
FROM parties p
CROSS JOIN LATERAL (SELECT upper(regexp_replace(coalesce(p.bank_branch, ''), '[^0-9Xx-]', '', 'g')) AS clean) br
CROSS JOIN LATERAL (SELECT upper(regexp_replace(coalesce(p.bank_account, ''), '[^0-9Xx-]', '', 'g')) AS clean) ac
LEFT JOIN LATERAL (
    SELECT f.ispb FROM financial_institutions f
    WHERE f.code = substring(p.bank FROM '^\s*([0-9]{3})')
       OR (substring(p.bank FROM '^\s*([0-9]{3})') IS NULL
           AND (unaccent(lower(f.short_name)) = unaccent(lower(trim(p.bank)))
                OR unaccent(lower(f.name)) = unaccent(lower(trim(p.bank)))))
    ORDER BY f.listed DESC
    LIMIT 1
) fi ON true
WHERE nullif(trim(p.bank), '') IS NOT NULL OR nullif(trim(p.bank_account), '') IS NOT NULL;

ALTER TABLE parties
    DROP COLUMN bank,
    DROP COLUMN bank_branch,
    DROP COLUMN bank_account,
    DROP COLUMN bank_account_type,
    DROP COLUMN bank_account_holder,
    DROP COLUMN bank_account_holder_document;

-- +goose Down
ALTER TABLE parties
    ADD COLUMN bank TEXT,
    ADD COLUMN bank_branch TEXT,
    ADD COLUMN bank_account TEXT,
    ADD COLUMN bank_account_type TEXT CHECK (bank_account_type IN ('checking', 'savings', 'payment')),
    ADD COLUMN bank_account_holder TEXT,
    ADD COLUMN bank_account_holder_document VARCHAR(14);
UPDATE parties p
SET bank = coalesce(f.code || ' - ' || f.short_name, a.legacy_bank),
    bank_branch = a.branch || coalesce('-' || a.branch_digit, ''),
    bank_account = a.number || coalesce('-' || a.number_digit, ''),
    bank_account_type = a.account_type,
    bank_account_holder = a.holder_name,
    bank_account_holder_document = a.holder_document
FROM bank_accounts a
LEFT JOIN financial_institutions f ON f.ispb = a.ispb
WHERE a.party_id = p.id AND a.is_default;
DROP TABLE bank_accounts;
DROP FUNCTION notify_bank_account_change();
