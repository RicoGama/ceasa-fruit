-- Cheques: os recebidos de clientes (carteira) e os emitidos pela empresa.
--
-- Na CEASA o cheque recebido de um cliente muitas vezes é repassado a um
-- fornecedor; por isso o sistema guarda ONDE cada cheque está (status) e o
-- caminho que ele fez (check_movements): recebido, depositado, devolvido
-- (com a alínea), reapresentado, compensado, repassado...
--
-- Recebidos:  in_hand (em carteira) -> deposited -> cleared | returned
--             returned -> deposited (reapresentação) | redeemed (cliente resgatou)
--             in_hand -> passed_on (repassado a fornecedor) -> returned | cleared
--             in_hand -> redeemed | cancelled (cadastro errado)
-- Emitidos:   issued -> cleared | returned | cancelled (sustado); returned -> cleared
-- As regras ficam em internal/check.

-- +goose Up
CREATE TABLE checks (
    id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    direction          TEXT          NOT NULL CHECK (direction IN ('received', 'issued')),
    ispb               CHAR(8)       NOT NULL REFERENCES financial_institutions (ispb),
    branch             VARCHAR(5)    NOT NULL CHECK (branch ~ '^[0-9]{1,5}$'),
    account            VARCHAR(23)   NOT NULL CHECK (account ~ '^[0-9]{1,20}(-[0-9X]{1,2})?$'),
    number             VARCHAR(10)   NOT NULL CHECK (number ~ '^[0-9]{1,10}$'),
    amount             money_amount  NOT NULL CHECK (amount > 0),
    issue_date         DATE          NOT NULL,           -- emissão
    good_for           DATE          NOT NULL,           -- "bom para" (à vista = a emissão)
    issuer_name        TEXT          NOT NULL,           -- emitente (titular da conta do cheque)
    issuer_document    VARCHAR(14),
    -- Recebido: de quem recebemos (cliente). Emitido: a quem pagamos (fornecedor).
    party_id           BIGINT        REFERENCES parties (id),
    -- Emitido: conta da empresa de onde sai. Recebido: onde foi depositado por último.
    company_account_id BIGINT        REFERENCES bank_accounts (id),
    status             TEXT          NOT NULL,
    returns_count      SMALLINT      NOT NULL DEFAULT 0, -- quantas vezes voltou
    notes              TEXT,
    version            INTEGER       NOT NULL DEFAULT 1,
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CHECK (good_for >= issue_date),
    CHECK ((direction = 'received' AND status IN ('in_hand', 'deposited', 'cleared', 'returned', 'passed_on', 'redeemed', 'cancelled'))
        OR (direction = 'issued' AND status IN ('issued', 'cleared', 'returned', 'cancelled'))),
    CHECK (direction = 'received' OR company_account_id IS NOT NULL)
);
-- O mesmo cheque (banco, agência, conta e número) não entra duas vezes.
CREATE UNIQUE INDEX checks_unique_idx ON checks (ispb, branch, account, number) WHERE status <> 'cancelled';
CREATE INDEX checks_status_idx ON checks (direction, status, good_for);
CREATE INDEX checks_party_idx ON checks (party_id);

CREATE TABLE check_movements (
    id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    check_id           BIGINT        NOT NULL REFERENCES checks (id) ON DELETE CASCADE,
    kind               TEXT          NOT NULL CHECK (kind IN ('register', 'deposit', 'clear', 'return', 'pass_on', 'redeem', 'cancel')),
    occurred_on        DATE          NOT NULL,
    company_account_id BIGINT        REFERENCES bank_accounts (id), -- depósito
    party_id           BIGINT        REFERENCES parties (id),       -- repasse: para qual fornecedor
    return_reason      TEXT,                                        -- alínea da devolução (11, 12, 21...)
    notes              TEXT,
    created_by         BIGINT        REFERENCES users (id),
    created_at         TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CHECK (kind <> 'return' OR return_reason IS NOT NULL),
    CHECK (kind <> 'deposit' OR company_account_id IS NOT NULL),
    CHECK (kind <> 'pass_on' OR party_id IS NOT NULL)
);
CREATE INDEX check_movements_check_idx ON check_movements (check_id, id);

CREATE TRIGGER checks_notify AFTER INSERT OR UPDATE OR DELETE ON checks
    FOR EACH ROW EXECUTE FUNCTION notify_change('checks', 'id');
CREATE TRIGGER check_movements_notify AFTER INSERT OR UPDATE OR DELETE ON check_movements
    FOR EACH ROW EXECUTE FUNCTION notify_change('checks', 'check_id');
CREATE TRIGGER checks_audit AFTER INSERT OR UPDATE OR DELETE ON checks
    FOR EACH ROW EXECUTE FUNCTION audit_row('check', 'id', '');
CREATE TRIGGER check_movements_audit AFTER INSERT OR UPDATE OR DELETE ON check_movements
    FOR EACH ROW EXECUTE FUNCTION audit_row('check', 'check_id', 'created_by');

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, p.permission
FROM roles r
JOIN (VALUES
    ('manager', 'checks.view'), ('manager', 'checks.edit'),
    ('finance', 'checks.view'), ('finance', 'checks.edit')
) AS p (role_key, permission) ON p.role_key = r.key
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission IN ('checks.view', 'checks.edit');
DROP TABLE check_movements;
DROP TABLE checks;
