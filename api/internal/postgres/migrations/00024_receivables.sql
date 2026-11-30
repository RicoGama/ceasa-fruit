-- +goose Up
-- Contas a receber, caixa do turno e limite de crédito (vendas, etapa 3).
--
-- A conta a receber é a própria parcela da venda (sale_installments): não há
-- cópia. Cada pagamento é um recebimento (receipts), que pode ser parcial e é
-- desfeito por estorno, nunca apagado. Dinheiro recebido entra no caixa do
-- turno de quem recebeu (cash_sessions), que abre com o troco e fecha com o
-- valor contado.

ALTER TABLE sale_installments
    ADD COLUMN paid_amount money_amount NOT NULL DEFAULT 0 CHECK (paid_amount >= 0),
    ADD COLUMN paid_at     TIMESTAMPTZ, -- quando foi quitada
    ADD CONSTRAINT sale_installments_paid_check CHECK (paid_amount <= amount),
    ADD CONSTRAINT sale_installments_paid_at_check CHECK ((paid_at IS NOT NULL) = (paid_amount = amount));
CREATE INDEX sale_installments_open_idx ON sale_installments (due_date) WHERE paid_at IS NULL;

-- Caixa do turno: um aberto por pessoa.
CREATE TABLE cash_sessions (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         BIGINT       NOT NULL REFERENCES users (id),
    opened_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    opening_amount  money_amount NOT NULL CHECK (opening_amount >= 0), -- troco
    closed_at       TIMESTAMPTZ,
    expected_amount money_amount, -- o que devia ter em dinheiro ao fechar
    counted_amount  money_amount CHECK (counted_amount >= 0), -- o que foi contado
    notes           TEXT,
    version         INTEGER      NOT NULL DEFAULT 1,
    CHECK ((closed_at IS NULL) = (counted_amount IS NULL)),
    CHECK ((closed_at IS NULL) = (expected_amount IS NULL))
);
CREATE UNIQUE INDEX cash_sessions_open_idx ON cash_sessions (user_id) WHERE closed_at IS NULL;
CREATE INDEX cash_sessions_opened_idx ON cash_sessions (opened_at DESC);

-- Sangria (tirar dinheiro do caixa) e suprimento (pôr troco).
CREATE TABLE cash_movements (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    session_id BIGINT       NOT NULL REFERENCES cash_sessions (id),
    kind       TEXT         NOT NULL CHECK (kind IN ('supply', 'withdrawal')),
    amount     money_amount NOT NULL CHECK (amount > 0),
    reason     TEXT         NOT NULL,
    created_by BIGINT       REFERENCES users (id),
    created_at TIMESTAMPTZ  NOT NULL DEFAULT now()
);
CREATE INDEX cash_movements_session_idx ON cash_movements (session_id);

CREATE TABLE receipts (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sale_id         BIGINT       NOT NULL REFERENCES sales (id),
    installment_id  BIGINT       NOT NULL REFERENCES sale_installments (id),
    amount          money_amount NOT NULL CHECK (amount > 0),
    method          TEXT         NOT NULL CHECK (method IN ('cash', 'pix', 'card', 'check', 'boleto', 'transfer')),
    received_on     DATE         NOT NULL,
    cash_session_id BIGINT       REFERENCES cash_sessions (id),
    check_id        BIGINT       REFERENCES checks (id),
    notes           TEXT,
    created_by      BIGINT       REFERENCES users (id),
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    reversed_at     TIMESTAMPTZ,
    reversed_by     BIGINT       REFERENCES users (id),
    reverse_reason  TEXT,
    CHECK ((method = 'check') = (check_id IS NOT NULL)),
    CHECK (method <> 'cash' OR cash_session_id IS NOT NULL),
    CHECK ((reversed_at IS NULL) = (reverse_reason IS NULL))
);
CREATE INDEX receipts_installment_idx ON receipts (installment_id);
CREATE INDEX receipts_sale_idx ON receipts (sale_id);
CREATE INDEX receipts_session_idx ON receipts (cash_session_id);

-- Limite de crédito do cliente (vazio = sem limite) e quem liberou a venda acima dele.
ALTER TABLE customers ADD COLUMN credit_limit money_amount CHECK (credit_limit >= 0);
ALTER TABLE sales ADD COLUMN credit_override_by BIGINT REFERENCES users (id);

-- Tempo real e histórico.
CREATE TRIGGER sale_installments_notify AFTER INSERT OR UPDATE OR DELETE ON sale_installments
    FOR EACH ROW EXECUTE FUNCTION notify_change('receivables', 'sale_id');
CREATE TRIGGER receipts_notify AFTER INSERT OR UPDATE OR DELETE ON receipts
    FOR EACH ROW EXECUTE FUNCTION notify_change('receivables', 'sale_id');
CREATE TRIGGER receipts_audit AFTER INSERT OR UPDATE OR DELETE ON receipts
    FOR EACH ROW EXECUTE FUNCTION audit_row('sale', 'sale_id', '');
CREATE TRIGGER cash_sessions_notify AFTER INSERT OR UPDATE OR DELETE ON cash_sessions
    FOR EACH ROW EXECUTE FUNCTION notify_change('cash', 'id');
CREATE TRIGGER cash_sessions_audit AFTER INSERT OR UPDATE OR DELETE ON cash_sessions
    FOR EACH ROW EXECUTE FUNCTION audit_row('cash_session', 'id', '');
CREATE TRIGGER cash_movements_notify AFTER INSERT OR UPDATE OR DELETE ON cash_movements
    FOR EACH ROW EXECUTE FUNCTION notify_change('cash', 'session_id');
CREATE TRIGGER cash_movements_audit AFTER INSERT OR UPDATE OR DELETE ON cash_movements
    FOR EACH ROW EXECUTE FUNCTION audit_row('cash_session', 'session_id', '');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES
    ('manager', 'receivables.view'), ('manager', 'receivables.edit'), ('manager', 'cash.operate'), ('manager', 'credit.override'),
    ('finance', 'receivables.view'), ('finance', 'receivables.edit'), ('finance', 'cash.operate'),
    ('seller',  'cash.operate')
) AS p (role_key, permission) ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission IN ('receivables.view', 'receivables.edit', 'cash.operate', 'credit.override');
DROP TRIGGER sale_installments_notify ON sale_installments;
ALTER TABLE sales DROP COLUMN credit_override_by;
ALTER TABLE customers DROP COLUMN credit_limit;
DROP TABLE receipts;
DROP TABLE cash_movements;
DROP TABLE cash_sessions;
DROP INDEX sale_installments_open_idx;
ALTER TABLE sale_installments DROP CONSTRAINT sale_installments_paid_at_check,
    DROP CONSTRAINT sale_installments_paid_check, DROP COLUMN paid_at, DROP COLUMN paid_amount;
