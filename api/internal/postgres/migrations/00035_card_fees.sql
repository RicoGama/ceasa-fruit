-- +goose Up
-- Maquininhas de cartão (credenciadoras) e as taxas de cada uma: quanto a
-- credenciadora desconta e em quantos dias o dinheiro cai, por modalidade
-- (débito, crédito à vista, crédito parcelado de 2 a 12 vezes, Pix na
-- maquininha). Parte A: o cadastro e o simulador. Parte B: o recebimento em
-- cartão passa a usar (bruto, taxa e líquido).
CREATE TABLE card_acquirers (
    id                      BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name                    TEXT        NOT NULL,              -- ex.: "Stone do caixa 1"
    -- Parcelado: com antecipação, o líquido cai todo de uma vez no prazo da
    -- taxa; sem, cada parcela cai 30 dias depois da anterior.
    anticipate_installments BOOLEAN     NOT NULL DEFAULT false,
    bank_account_id         BIGINT      REFERENCES bank_accounts (id), -- onde o dinheiro cai (conta da empresa)
    active                  BOOLEAN     NOT NULL DEFAULT true,
    notes                   TEXT,
    version                 INTEGER     NOT NULL DEFAULT 1,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX card_acquirers_name_idx ON card_acquirers (lower(name));

CREATE TABLE card_fee_rates (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    acquirer_id     BIGINT       NOT NULL REFERENCES card_acquirers (id) ON DELETE CASCADE,
    modality        TEXT         NOT NULL CHECK (modality IN ('debit', 'credit', 'pix')),
    installments    SMALLINT     NOT NULL DEFAULT 1 CHECK (installments BETWEEN 1 AND 12),
    fee_percent     percent_rate NOT NULL CHECK (fee_percent >= 0 AND fee_percent < 100),
    settlement_days SMALLINT     NOT NULL CHECK (settlement_days BETWEEN 0 AND 400), -- D+N
    CHECK (modality = 'credit' OR installments = 1),
    UNIQUE (acquirer_id, modality, installments)
);

CREATE TRIGGER card_acquirers_notify AFTER INSERT OR UPDATE OR DELETE ON card_acquirers
    FOR EACH ROW EXECUTE FUNCTION notify_change('card_fees', 'id');
CREATE TRIGGER card_acquirers_audit AFTER INSERT OR UPDATE OR DELETE ON card_acquirers
    FOR EACH ROW EXECUTE FUNCTION audit_row('card_acquirer', 'id', '');
CREATE TRIGGER card_fee_rates_notify AFTER INSERT OR UPDATE OR DELETE ON card_fee_rates
    FOR EACH ROW EXECUTE FUNCTION notify_change('card_fees', 'acquirer_id');
CREATE TRIGGER card_fee_rates_audit AFTER INSERT OR UPDATE OR DELETE ON card_fee_rates
    FOR EACH ROW EXECUTE FUNCTION audit_row('card_acquirer', 'acquirer_id', '');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, 'card_fees.edit' FROM roles r WHERE r.key IN ('manager', 'finance')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'card_fees.edit';
DROP TABLE card_fee_rates;
DROP TABLE card_acquirers;
