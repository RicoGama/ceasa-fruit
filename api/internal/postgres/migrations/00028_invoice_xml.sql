-- +goose Up

-- Numeração das notas: o próximo número de cada ambiente, modelo e série.
-- Quem já emitia em outro sistema começa do número seguinte ao último.
-- O número só é tomado na transmissão (etapa 5c), para não deixar buraco.
CREATE TABLE invoice_sequences (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- Sempre 1: a numeração entra no histórico da configuração fiscal.
    settings_id SMALLINT NOT NULL DEFAULT 1 REFERENCES fiscal_settings (id),
    environment TEXT     NOT NULL CHECK (environment IN ('homologation', 'production')),
    model       SMALLINT NOT NULL CHECK (model IN (55, 65)),
    series      SMALLINT NOT NULL CHECK (series BETWEEN 0 AND 999),
    next_number INTEGER  NOT NULL DEFAULT 1 CHECK (next_number BETWEEN 1 AND 999999999),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (environment, model, series)
);

-- Responsável técnico (quem fez o sistema; algumas UFs exigem na nota) e os
-- endereços do QR Code da NFC-e, que cada SEFAZ publica (padrão: RJ).
ALTER TABLE fiscal_settings
    ADD COLUMN tech_cnpj        CHAR(14) CHECK (tech_cnpj ~ '^[0-9]{14}$'),
    ADD COLUMN tech_contact     TEXT,
    ADD COLUMN tech_email       TEXT,
    ADD COLUMN tech_phone       TEXT CHECK (tech_phone ~ '^[0-9]{6,14}$'),
    ADD COLUMN nfce_qrcode_url  TEXT NOT NULL DEFAULT 'https://consultadfe.fazenda.rj.gov.br/consultaNFCe/QRCode',
    ADD COLUMN nfce_consult_url TEXT NOT NULL DEFAULT 'www.fazenda.rj.gov.br/nfce/consulta',
    ADD CONSTRAINT fiscal_settings_tech_check CHECK (
        (tech_cnpj IS NULL) = (tech_contact IS NULL) AND (tech_cnpj IS NULL) = (tech_email IS NULL)
        AND (tech_cnpj IS NULL) = (tech_phone IS NULL));

CREATE TRIGGER invoice_sequences_notify AFTER INSERT OR UPDATE OR DELETE ON invoice_sequences
    FOR EACH ROW EXECUTE FUNCTION notify_change('fiscal', 'id');
CREATE TRIGGER invoice_sequences_audit AFTER INSERT OR UPDATE OR DELETE ON invoice_sequences
    FOR EACH ROW EXECUTE FUNCTION audit_row('fiscal_settings', 'settings_id', 'settings_id');

-- +goose Down
ALTER TABLE fiscal_settings
    DROP CONSTRAINT fiscal_settings_tech_check,
    DROP COLUMN nfce_consult_url, DROP COLUMN nfce_qrcode_url, DROP COLUMN tech_phone,
    DROP COLUMN tech_email, DROP COLUMN tech_contact, DROP COLUMN tech_cnpj;
DROP TABLE invoice_sequences;
