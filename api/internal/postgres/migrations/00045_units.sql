-- +goose Up
-- Boxes (unidades): a empresa opera em mais de um box da CEASA, cada um no
-- seu pavilhão, com um servidor só (no box principal; o outro acessa pela
-- internet). Cada box tem os seus locais de estoque, balcões e vendas:
--   - o lote está num local, e o local é de um box: o saldo do box é a soma
--     dos lotes dos locais dele;
--   - a venda é de um box e só baixa lotes daquele box;
--   - o balcão (caixa) é de um box;
--   - o usuário pode ter um box de trabalho (o padrão das telas dele).
-- Com um box só, o sistema funciona como antes (as telas escondem a escolha).
CREATE TABLE units (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       TEXT        NOT NULL CHECK (length(trim(name)) > 0),
    is_main    BOOLEAN     NOT NULL DEFAULT false, -- o box principal (onde fica o servidor)
    notes      TEXT,
    active     BOOLEAN     NOT NULL DEFAULT true,
    version    INTEGER     NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (NOT is_main OR active)
);
CREATE UNIQUE INDEX units_name_idx ON units (lower(name));
CREATE UNIQUE INDEX units_one_main ON units (is_main) WHERE is_main;
INSERT INTO units (name, is_main) VALUES ('Box principal', true);

-- Tudo o que já existe fica no box principal.
ALTER TABLE stock_locations ADD COLUMN unit_id BIGINT REFERENCES units (id);
UPDATE stock_locations SET unit_id = (SELECT id FROM units WHERE is_main);
ALTER TABLE stock_locations ALTER COLUMN unit_id SET NOT NULL;
-- Um local padrão por box; o nome se repete entre boxes ("Câmara 1" nos dois).
DROP INDEX stock_locations_one_default;
CREATE UNIQUE INDEX stock_locations_one_default ON stock_locations (unit_id) WHERE is_default;
DROP INDEX stock_locations_name_idx;
CREATE UNIQUE INDEX stock_locations_name_idx ON stock_locations (unit_id, lower(name)) WHERE active;

ALTER TABLE cash_registers ADD COLUMN unit_id BIGINT REFERENCES units (id);
UPDATE cash_registers SET unit_id = (SELECT id FROM units WHERE is_main);
ALTER TABLE cash_registers ALTER COLUMN unit_id SET NOT NULL;
DROP INDEX cash_registers_name_idx; -- o nome se repete entre boxes ("Balcão 1" nos dois)
CREATE UNIQUE INDEX cash_registers_name_idx ON cash_registers (unit_id, lower(name));

ALTER TABLE sales ADD COLUMN unit_id BIGINT REFERENCES units (id);
UPDATE sales SET unit_id = (SELECT id FROM units WHERE is_main);
ALTER TABLE sales ALTER COLUMN unit_id SET NOT NULL;
CREATE INDEX sales_unit_status_idx ON sales (unit_id, status);

ALTER TABLE users ADD COLUMN unit_id BIGINT REFERENCES units (id); -- vazio = sem box fixo (usa o principal)

CREATE TRIGGER units_notify AFTER INSERT OR UPDATE OR DELETE ON units
    FOR EACH ROW EXECUTE FUNCTION notify_change('units', 'id');
CREATE TRIGGER units_audit AFTER INSERT OR UPDATE OR DELETE ON units
    FOR EACH ROW EXECUTE FUNCTION audit_row('unit', 'id', '');

-- +goose Down
DROP TRIGGER units_audit ON units;
DROP TRIGGER units_notify ON units;
ALTER TABLE users DROP COLUMN unit_id;
DROP INDEX sales_unit_status_idx;
ALTER TABLE sales DROP COLUMN unit_id;
DROP INDEX cash_registers_name_idx;
ALTER TABLE cash_registers DROP COLUMN unit_id;
CREATE UNIQUE INDEX cash_registers_name_idx ON cash_registers (lower(name));
DROP INDEX stock_locations_name_idx;
DROP INDEX stock_locations_one_default;
ALTER TABLE stock_locations DROP COLUMN unit_id;
CREATE UNIQUE INDEX stock_locations_name_idx ON stock_locations (lower(name)) WHERE active;
CREATE UNIQUE INDEX stock_locations_one_default ON stock_locations (is_default) WHERE is_default;
DROP TABLE units;
