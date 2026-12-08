-- +goose Up
-- Balcões de faturamento (resposta 4.10 do box: são dois). Cada balcão tem
-- no máximo um caixa aberto por vez; cada pessoa, também. Quem abre o caixa
-- escolhe o balcão. Os caixas antigos ficam sem balcão.
CREATE TABLE cash_registers (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       TEXT        NOT NULL CHECK (length(trim(name)) > 0),
    active     BOOLEAN     NOT NULL DEFAULT true,
    version    INTEGER     NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX cash_registers_name_idx ON cash_registers (lower(name));
INSERT INTO cash_registers (name) VALUES ('Balcão 1'), ('Balcão 2');

ALTER TABLE cash_sessions ADD COLUMN register_id BIGINT REFERENCES cash_registers (id);
CREATE UNIQUE INDEX cash_sessions_open_register_idx ON cash_sessions (register_id) WHERE closed_at IS NULL;

CREATE TRIGGER cash_registers_notify AFTER INSERT OR UPDATE OR DELETE ON cash_registers
    FOR EACH ROW EXECUTE FUNCTION notify_change('cash', 'id');
CREATE TRIGGER cash_registers_audit AFTER INSERT OR UPDATE OR DELETE ON cash_registers
    FOR EACH ROW EXECUTE FUNCTION audit_row('cash_register', 'id', '');

-- +goose Down
DROP INDEX cash_sessions_open_register_idx;
ALTER TABLE cash_sessions DROP COLUMN register_id;
DROP TABLE cash_registers;
