-- +goose Up
-- Etapa 5d: DANFE, cupom, e-mail, contingência e guarda dos XML.

-- Contingência. tpEmis da nota transmitida:
--   1 normal
--   6 SVC-AN: a NF-e vai para a SEFAZ virtual de contingência (a SVRS caiu)
--   9 offline: a NFC-e sai assinada e impressa na hora e vai para a SEFAZ
--     quando ela voltar (prazo de 24 horas)
-- Ao entrar em contingência a chave muda (o tpEmis faz parte dela). A chave
-- e o XML da tentativa normal ficam em replaced_*: se a SEFAZ responder que
-- a nota normal já tinha sido autorizada (a resposta é que se perdeu), vale
-- a normal.
ALTER TABLE invoices
    ADD COLUMN emission_type      SMALLINT NOT NULL DEFAULT 1 CHECK (emission_type IN (1, 6, 9)),
    ADD COLUMN contingency_at     TIMESTAMPTZ,
    ADD COLUMN contingency_reason TEXT,
    ADD COLUMN replaced_key       TEXT,
    ADD COLUMN replaced_xml       TEXT,
    -- Último envio da nota por e-mail ao cliente.
    ADD COLUMN emailed_to         TEXT,
    ADD COLUMN emailed_at         TIMESTAMPTZ;

-- Impressão e e-mail.
ALTER TABLE fiscal_settings
    ADD COLUMN danfe_copies       SMALLINT NOT NULL DEFAULT 1 CHECK (danfe_copies BETWEEN 1 AND 5),
    ADD COLUMN receipt_copies     SMALLINT NOT NULL DEFAULT 1 CHECK (receipt_copies BETWEEN 1 AND 5),
    ADD COLUMN receipt_auto_print BOOLEAN  NOT NULL DEFAULT true, -- cupom sai sozinho quando a NFC-e é autorizada
    ADD COLUMN email_invoices     BOOLEAN  NOT NULL DEFAULT true; -- nota autorizada vai por e-mail ao cliente

-- Guarda dos XML (5 anos, art. 173 do CTN): nota que passou pela SEFAZ não
-- se apaga. Só rascunho e rejeitada podem sair (refazer o rascunho).
-- +goose StatementBegin
CREATE FUNCTION invoices_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status NOT IN ('draft', 'rejected') THEN
        RAISE EXCEPTION 'invoice % (%) must be kept: fiscal documents are stored for 5 years', OLD.id, OLD.status
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
END $$;
-- +goose StatementEnd
CREATE TRIGGER invoices_keep BEFORE DELETE ON invoices FOR EACH ROW EXECUTE FUNCTION invoices_keep();

-- +goose StatementBegin
CREATE FUNCTION fiscal_xml_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% must be kept: fiscal documents are stored for 5 years', TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END $$;
-- +goose StatementEnd
CREATE TRIGGER invoice_events_keep BEFORE DELETE ON invoice_events FOR EACH ROW EXECUTE FUNCTION fiscal_xml_keep();
CREATE TRIGGER invoice_inutilizations_keep BEFORE DELETE ON invoice_inutilizations FOR EACH ROW EXECUTE FUNCTION fiscal_xml_keep();

-- +goose Down
DROP TRIGGER invoice_inutilizations_keep ON invoice_inutilizations;
DROP TRIGGER invoice_events_keep ON invoice_events;
DROP FUNCTION fiscal_xml_keep();
DROP TRIGGER invoices_keep ON invoices;
DROP FUNCTION invoices_keep();
ALTER TABLE fiscal_settings DROP COLUMN email_invoices, DROP COLUMN receipt_auto_print, DROP COLUMN receipt_copies,
    DROP COLUMN danfe_copies;
ALTER TABLE invoices DROP COLUMN emailed_at, DROP COLUMN emailed_to, DROP COLUMN replaced_xml, DROP COLUMN replaced_key,
    DROP COLUMN contingency_reason, DROP COLUMN contingency_at, DROP COLUMN emission_type;
