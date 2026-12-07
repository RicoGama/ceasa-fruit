-- +goose Up
-- Maquininhas, parte B: o recebimento em cartão (ou Pix pela maquininha)
-- guarda a maquininha, a modalidade, as parcelas, a taxa da época e o
-- líquido; e os repasses previstos (quando a credenciadora deposita), para
-- conferir com o extrato.
ALTER TABLE receipts
    ADD COLUMN card_acquirer_id   BIGINT REFERENCES card_acquirers (id),
    ADD COLUMN card_modality      TEXT CHECK (card_modality IN ('debit', 'credit', 'pix')),
    ADD COLUMN card_installments  SMALLINT CHECK (card_installments BETWEEN 1 AND 12),
    ADD COLUMN card_fee_percent   percent_rate,
    ADD COLUMN card_fee           money_amount CHECK (card_fee >= 0),
    ADD COLUMN card_net           money_amount,
    ADD COLUMN card_authorization TEXT, -- NSU / código de autorização do comprovante
    -- Tudo junto ou nada; cartão = débito/crédito, Pix = modalidade Pix.
    ADD CONSTRAINT receipts_card_all CHECK (
        (card_acquirer_id IS NULL) = (card_modality IS NULL)
        AND (card_acquirer_id IS NULL) = (card_installments IS NULL)
        AND (card_acquirer_id IS NULL) = (card_fee_percent IS NULL)
        AND (card_acquirer_id IS NULL) = (card_fee IS NULL)
        AND (card_acquirer_id IS NULL) = (card_net IS NULL)),
    ADD CONSTRAINT receipts_card_method CHECK (
        card_acquirer_id IS NULL
        OR (method = 'card' AND card_modality IN ('debit', 'credit'))
        OR (method = 'pix' AND card_modality = 'pix'));
CREATE INDEX receipts_card_acquirer_idx ON receipts (card_acquirer_id) WHERE card_acquirer_id IS NOT NULL;

-- Repasses previstos de cada recebimento em cartão.
CREATE TABLE card_settlements (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    receipt_id  BIGINT       NOT NULL REFERENCES receipts (id),
    number      SMALLINT     NOT NULL CHECK (number >= 1),
    expected_on DATE         NOT NULL,
    amount      money_amount NOT NULL CHECK (amount >= 0), -- líquido desta parcela
    UNIQUE (receipt_id, number)
);
CREATE INDEX card_settlements_expected_idx ON card_settlements (expected_on);

CREATE TRIGGER card_settlements_notify AFTER INSERT OR UPDATE OR DELETE ON card_settlements
    FOR EACH ROW EXECUTE FUNCTION notify_change('receivables', 'receipt_id');

-- +goose Down
DROP TABLE card_settlements;
DROP INDEX receipts_card_acquirer_idx;
ALTER TABLE receipts DROP CONSTRAINT receipts_card_method, DROP CONSTRAINT receipts_card_all,
    DROP COLUMN card_authorization, DROP COLUMN card_net, DROP COLUMN card_fee, DROP COLUMN card_fee_percent,
    DROP COLUMN card_installments, DROP COLUMN card_modality, DROP COLUMN card_acquirer_id;
