-- Locais de estoque: onde a mercadoria fica (o box, cada câmara fria, um
-- depósito). O estoque por lote vai dizer em qual local cada lote está, e o
-- monitoramento das câmaras usa a faixa de temperatura de cada uma.
--
-- Local padrão: para onde a mercadoria vai quando ninguém escolhe (o box).

-- +goose Up
-- Temperatura em °C com 1 casa (2,5 °C). O sqlc gera temperature.Celsius.
CREATE DOMAIN temperature_c AS NUMERIC(4, 1) CHECK (VALUE BETWEEN -50 AND 60);

CREATE TABLE stock_locations (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       TEXT          NOT NULL,
    kind       TEXT          NOT NULL CHECK (kind IN ('box', 'cold_room', 'warehouse', 'other')),
    -- Faixa de trabalho, só da câmara fria (fora dela, o sistema avisa).
    min_temp   temperature_c,
    max_temp   temperature_c,
    is_default BOOLEAN       NOT NULL DEFAULT false,
    notes      TEXT,
    active     BOOLEAN       NOT NULL DEFAULT true,
    version    INTEGER       NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ   NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ   NOT NULL DEFAULT now(),
    CHECK (kind = 'cold_room' OR (min_temp IS NULL AND max_temp IS NULL)),
    CHECK (min_temp IS NULL OR max_temp IS NULL OR min_temp < max_temp),
    CHECK (NOT is_default OR active)
);
CREATE UNIQUE INDEX stock_locations_name_idx ON stock_locations (lower(name)) WHERE active;
CREATE UNIQUE INDEX stock_locations_one_default ON stock_locations (is_default) WHERE is_default;

CREATE TRIGGER stock_locations_notify AFTER INSERT OR UPDATE OR DELETE ON stock_locations
    FOR EACH ROW EXECUTE FUNCTION notify_change('stock_locations', 'id');
CREATE TRIGGER stock_locations_audit AFTER INSERT OR UPDATE OR DELETE ON stock_locations
    FOR EACH ROW EXECUTE FUNCTION audit_row('stock_location', 'id', '');

-- Todo box começa com ele mesmo como local (e padrão).
INSERT INTO stock_locations (name, kind, is_default) VALUES ('Box', 'box', true);

INSERT INTO role_permissions (role_id, permission)
SELECT r.id, 'stock_locations.edit' FROM roles r WHERE r.key = 'manager'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'stock_locations.edit';
DROP TABLE stock_locations;
DROP DOMAIN temperature_c;
