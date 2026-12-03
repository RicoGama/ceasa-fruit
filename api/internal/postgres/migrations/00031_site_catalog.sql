-- +goose Up
-- Catálogo do site institucional. O site fica numa VPS e o sistema no box:
-- o box envia a lista para a VPS (só o box inicia a conexão). Os itens do
-- site são genéricos ("Maçã", "Uva") e não os produtos do estoque.
CREATE TABLE site_items (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name          TEXT        NOT NULL,
    category      TEXT        NOT NULL CHECK (category IN ('fruit', 'exotic', 'egg')),
    description   TEXT,
    select_option BOOLEAN     NOT NULL DEFAULT FALSE, -- dá para cotar na linha Faisão Select
    line          TEXT        CHECK (line IN ('faisaozinho', 'select')), -- item que é uma linha própria ("Conhecer a linha")
    position      INTEGER     NOT NULL DEFAULT 0,
    active        BOOLEAN     NOT NULL DEFAULT TRUE,
    version       INTEGER     NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX site_items_name_idx ON site_items (lower(name));

-- Situação do envio para o site (registro único).
CREATE TABLE site_sync (
    id              SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    last_hash       TEXT,
    last_success_at TIMESTAMPTZ,
    last_attempt_at TIMESTAMPTZ,
    last_error      TEXT,
    last_error_at   TIMESTAMPTZ
);
INSERT INTO site_sync DEFAULT VALUES;

INSERT INTO site_items (name, category, description, select_option, line, position) VALUES
    ('Maçã', 'fruit', 'Variedade, calibre e embalagem na cotação.', TRUE, NULL, 10),
    ('Maçãs Faisãozinho', 'fruit', 'Maçãs pequenas em embalagem de 850 g. Disponibilidade sob consulta.', FALSE, 'faisaozinho', 20),
    ('Pera', 'fruit', 'Maturação e formato de fornecimento na cotação.', TRUE, NULL, 30),
    ('Uva', 'fruit', 'Consulte a variedade e a apresentação disponíveis.', TRUE, NULL, 40),
    ('Laranja', 'fruit', 'Informe se o destino é exposição no varejo ou produção de suco.', FALSE, NULL, 50),
    ('Morango', 'fruit', 'Consulte o peso por embalagem e a disponibilidade.', FALSE, NULL, 60),
    ('Banana', 'fruit', 'Informe a variedade e o estágio de maturação desejados.', FALSE, NULL, 70),
    ('Manga', 'fruit', 'Consulte as variedades e os calibres da safra.', FALSE, NULL, 80),
    ('Abacaxi', 'fruit', 'Informe o calibre desejado e a quantidade.', FALSE, NULL, 90),
    ('Mamão', 'fruit', 'Consulte as opções de variedade e maturação.', FALSE, NULL, 100),
    ('Melancia', 'fruit', 'Informe a faixa de peso desejada por fruta.', FALSE, NULL, 110),
    ('Melão', 'fruit', 'Consulte variedade e peso por caixa.', FALSE, NULL, 120),
    ('Limão', 'fruit', 'Informe a variedade e o volume desejados.', FALSE, NULL, 130),
    ('Abacate', 'fruit', 'Variedade, calibre e maturação sob consulta.', FALSE, NULL, 140),
    ('Ameixa', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 150),
    ('Goiaba', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 160),
    ('Maçã Importada', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 170),
    ('Manga Tommy', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 180),
    ('Maracujá', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 190),
    ('Melão Amarelo', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 200),
    ('Melão Orange', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 210),
    ('Melão Pé de Sapo', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 220),
    ('Melão Redinha', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 230),
    ('Uva sem caroço', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 240),
    ('Uva Itália', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 250),
    ('Uva Rubi', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 260),
    ('Pêssego', 'fruit', 'Classificação, embalagem e disponibilidade na cotação.', FALSE, NULL, 270);

CREATE TRIGGER site_items_notify AFTER INSERT OR UPDATE OR DELETE ON site_items
    FOR EACH ROW EXECUTE FUNCTION notify_change('site', 'id');
CREATE TRIGGER site_items_audit AFTER INSERT OR UPDATE OR DELETE ON site_items
    FOR EACH ROW EXECUTE FUNCTION audit_row('site_item', 'id', '');
CREATE TRIGGER site_sync_notify AFTER INSERT OR UPDATE ON site_sync
    FOR EACH ROW EXECUTE FUNCTION notify_change('site', 'id');

INSERT INTO role_permissions (role_id, permission)
SELECT id, 'site.edit' FROM roles WHERE key = 'manager'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'site.edit';
DROP TABLE site_sync;
DROP TABLE site_items;
