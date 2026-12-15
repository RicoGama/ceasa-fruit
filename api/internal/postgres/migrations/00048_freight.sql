-- +goose Up
-- Frete por km: quando o Faisão entrega, a venda cobra o frete pela distância
-- de carro do box até o cliente × o preço do km (configurável).
--
-- A distância é calculada uma vez por cliente e box (serviço de rotas) e fica
-- guardada: a venda não depende da internet. Quem vende pode corrigir a
-- distância do cliente (manual) e o valor do frete de uma venda (dentro do
-- limite de desconto do papel, quando for para menos).

-- Configuração (uma linha só). Sem preço do km = não cobra frete.
CREATE TABLE delivery_settings (
    id           SMALLINT     PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    price_per_km money_amount CHECK (price_per_km > 0),
    round_trip   BOOLEAN      NOT NULL DEFAULT false, -- cobra a volta do caminhão
    minimum_fee  money_amount NOT NULL DEFAULT 0 CHECK (minimum_fee >= 0),
    free_above   money_amount CHECK (free_above > 0),  -- pedido a partir deste valor: frete grátis
    version      INTEGER      NOT NULL DEFAULT 1,
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now()
);
INSERT INTO delivery_settings DEFAULT VALUES;

-- Onde fica o box (ponto de partida da entrega).
ALTER TABLE units
    ADD COLUMN address   TEXT,
    ADD COLUMN latitude  DOUBLE PRECISION CHECK (latitude BETWEEN -90 AND 90),
    ADD COLUMN longitude DOUBLE PRECISION CHECK (longitude BETWEEN -180 AND 180),
    ADD CONSTRAINT units_location CHECK ((latitude IS NULL) = (longitude IS NULL));

-- Onde fica o cliente: o endereço que foi localizado (se o endereço do
-- cadastro mudar, localiza de novo).
ALTER TABLE customers
    ADD COLUMN geo_address   TEXT,
    ADD COLUMN geo_latitude  DOUBLE PRECISION,
    ADD COLUMN geo_longitude DOUBLE PRECISION;

-- A localização é técnica: não entra no histórico de alterações do cliente.
DROP TRIGGER customers_audit ON customers;
CREATE TRIGGER customers_audit AFTER INSERT OR UPDATE OR DELETE ON customers
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'party_id', 'geo_address,geo_latitude,geo_longitude');

-- Distância de carro de cada box até o cliente.
CREATE TABLE customer_distances (
    customer_id BIGINT          NOT NULL REFERENCES customers (party_id) ON DELETE CASCADE,
    unit_id     BIGINT          NOT NULL REFERENCES units (id) ON DELETE CASCADE,
    km          quantity_amount NOT NULL CHECK (km >= 0),
    manual      BOOLEAN         NOT NULL DEFAULT false, -- alguém corrigiu: não recalcula sozinho
    geo_address TEXT,           -- o endereço usado no cálculo (manual: o da hora da correção)
    updated_by  BIGINT          REFERENCES users (id) ON DELETE SET NULL,
    updated_at  TIMESTAMPTZ     NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, unit_id)
);

-- O frete da venda. total = itens − desconto + frete.
ALTER TABLE sales
    ADD COLUMN freight              money_amount    NOT NULL DEFAULT 0 CHECK (freight >= 0),
    ADD COLUMN freight_km           quantity_amount CHECK (freight_km >= 0),
    ADD COLUMN freight_price_per_km money_amount,
    ADD COLUMN freight_round_trip   BOOLEAN,
    ADD COLUMN freight_suggested    money_amount, -- o que a regra calculou (o frete pode ter sido ajustado)
    ADD CONSTRAINT sales_freight_delivery CHECK (freight = 0 OR delivery_mode = 'delivery');
-- +goose StatementBegin
DO $$
DECLARE c text;
BEGIN
    SELECT conname INTO c FROM pg_constraint
    WHERE conrelid = 'sales'::regclass AND regexp_replace(pg_get_constraintdef(oid), '::numeric|[() ]', '', 'g') = 'CHECKtotal=subtotal-discount';
    EXECUTE format('ALTER TABLE sales DROP CONSTRAINT %I', c);
    SELECT conname INTO c FROM pg_constraint
    WHERE conrelid = 'invoices'::regclass AND regexp_replace(pg_get_constraintdef(oid), '::numeric|[() ]', '', 'g') = 'CHECKtotal=total_products-total_discount';
    EXECUTE format('ALTER TABLE invoices DROP CONSTRAINT %I', c);
END
$$;
-- +goose StatementEnd
ALTER TABLE sales ADD CONSTRAINT sales_total CHECK (total = subtotal - discount + freight);

-- Na nota: o frete total e o rateio por item (a SEFAZ exige vFrete nos itens
-- somando o total). Entra na base dos impostos.
ALTER TABLE invoices ADD COLUMN total_freight money_amount NOT NULL DEFAULT 0 CHECK (total_freight >= 0);
ALTER TABLE invoices ADD CONSTRAINT invoices_total CHECK (total = total_products - total_discount + total_freight);
ALTER TABLE invoice_items ADD COLUMN freight money_amount NOT NULL DEFAULT 0 CHECK (freight >= 0);

CREATE TRIGGER delivery_settings_notify AFTER INSERT OR UPDATE OR DELETE ON delivery_settings
    FOR EACH ROW EXECUTE FUNCTION notify_change('delivery', 'id');
CREATE TRIGGER delivery_settings_audit AFTER INSERT OR UPDATE OR DELETE ON delivery_settings
    FOR EACH ROW EXECUTE FUNCTION audit_row('delivery_settings', 'id', '');
CREATE TRIGGER customer_distances_notify AFTER INSERT OR UPDATE OR DELETE ON customer_distances
    FOR EACH ROW EXECUTE FUNCTION notify_change('customers', 'customer_id');
CREATE TRIGGER customer_distances_audit AFTER INSERT OR UPDATE OR DELETE ON customer_distances
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'customer_id', 'geo_address');

-- +goose Down
DROP TABLE customer_distances;
ALTER TABLE invoice_items DROP COLUMN freight;
ALTER TABLE invoices DROP CONSTRAINT invoices_total, DROP COLUMN total_freight;
ALTER TABLE invoices ADD CONSTRAINT invoices_check CHECK (total = total_products - total_discount);
ALTER TABLE sales DROP CONSTRAINT sales_total, DROP CONSTRAINT sales_freight_delivery,
    DROP COLUMN freight, DROP COLUMN freight_km, DROP COLUMN freight_price_per_km,
    DROP COLUMN freight_round_trip, DROP COLUMN freight_suggested;
ALTER TABLE sales ADD CONSTRAINT sales_check CHECK (total = subtotal - discount);
DROP TRIGGER customers_audit ON customers;
CREATE TRIGGER customers_audit AFTER INSERT OR UPDATE OR DELETE ON customers
    FOR EACH ROW EXECUTE FUNCTION audit_row('party', 'party_id', '');
ALTER TABLE customers DROP COLUMN geo_address, DROP COLUMN geo_latitude, DROP COLUMN geo_longitude;
ALTER TABLE units DROP CONSTRAINT units_location, DROP COLUMN address, DROP COLUMN latitude, DROP COLUMN longitude;
DROP TABLE delivery_settings;
