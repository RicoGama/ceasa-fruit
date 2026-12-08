-- +goose Up
-- Controle de pallets (resposta 1.12 do box: controlam a devolução de pallets
-- numa planilha do líder da logística). Cada movimentação é uma linha:
--   cliente:    lent (saiu com o cliente)     / returned (voltou do cliente)
--   fornecedor: received (veio do fornecedor) / given_back (devolvemos)
-- O saldo de cada um é a soma: quantos o cliente está com a gente, quantos
-- devemos ao fornecedor. Nunca se apaga: lançamento errado é cancelado, com
-- o motivo.
CREATE TABLE pallet_movements (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    party_id      BIGINT      NOT NULL REFERENCES parties (id),
    kind          TEXT        NOT NULL CHECK (kind IN ('lent', 'returned', 'received', 'given_back')),
    quantity      INTEGER     NOT NULL CHECK (quantity > 0 AND quantity <= 10000),
    occurred_on   DATE        NOT NULL,
    sale_id       BIGINT      REFERENCES sales (id),
    notes         TEXT,
    created_by    BIGINT      REFERENCES users (id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    cancelled_at  TIMESTAMPTZ,
    cancelled_by  BIGINT      REFERENCES users (id),
    cancel_reason TEXT,
    CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
    CHECK (sale_id IS NULL OR kind IN ('lent', 'returned'))
);
CREATE INDEX pallet_movements_party_idx ON pallet_movements (party_id, occurred_on DESC);
CREATE INDEX pallet_movements_sale_idx ON pallet_movements (sale_id) WHERE sale_id IS NOT NULL;

CREATE TRIGGER pallet_movements_notify AFTER INSERT OR UPDATE OR DELETE ON pallet_movements
    FOR EACH ROW EXECUTE FUNCTION notify_change('pallets', 'party_id');
CREATE TRIGGER pallet_movements_audit AFTER INSERT OR UPDATE OR DELETE ON pallet_movements
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'party_id', '');

-- +goose Down
DROP TABLE pallet_movements;
