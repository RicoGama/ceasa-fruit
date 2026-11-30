-- +goose Up
-- Cor do dia das etiquetas: cada dia da semana tem a cor do rolo de
-- etiqueta usado nas entradas daquele dia. Editável na tela, porque cada
-- box (e cada CEASA) pode usar uma sequência diferente.
CREATE TABLE day_colors (
    weekday    SMALLINT    PRIMARY KEY CHECK (weekday BETWEEN 0 AND 6), -- 0 = domingo
    name       TEXT        NOT NULL CHECK (length(name) BETWEEN 2 AND 20), -- "vermelho": o nome do rolo
    color      CHAR(7)     NOT NULL CHECK (color ~ '^#[0-9a-f]{6}$'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO day_colors (weekday, name, color) VALUES
    (0, 'cinza', '#6b7280'), (1, 'vermelho', '#dc2626'), (2, 'azul', '#2563eb'),
    (3, 'amarelo', '#facc15'), (4, 'verde', '#16a34a'), (5, 'laranja', '#f97316'),
    (6, 'roxo', '#9333ea');

CREATE TRIGGER day_colors_notify AFTER INSERT OR UPDATE OR DELETE ON day_colors
    FOR EACH ROW EXECUTE FUNCTION notify_change('day_colors', 'weekday');
CREATE TRIGGER day_colors_audit AFTER INSERT OR UPDATE OR DELETE ON day_colors
    FOR EACH ROW EXECUTE FUNCTION audit_row('day_color', 'weekday', '');

-- +goose Down
DROP TABLE day_colors;
