-- Frete por km ------------------------------------------------------------------------

-- name: GetDeliverySettings :one
SELECT * FROM delivery_settings WHERE id = 1;

-- name: UpdateDeliverySettings :execrows
UPDATE delivery_settings
SET price_per_km = sqlc.narg('price_per_km'), round_trip = @round_trip, minimum_fee = @minimum_fee,
    free_above = sqlc.narg('free_above'), version = version + 1, updated_at = now()
WHERE id = 1 AND version = @version;

-- name: GetUnitLocation :one
SELECT id, name, address, latitude, longitude FROM units WHERE id = @id;

-- name: SetUnitLocation :exec
UPDATE units SET address = sqlc.narg('address'), latitude = sqlc.narg('latitude'), longitude = sqlc.narg('longitude'),
    version = version + 1, updated_at = now()
WHERE id = @id;

-- name: GetCustomerGeo :one
-- O endereço do cliente montado para localizar ("Rua X, 10, Bairro, Cidade - UF, CEP").
SELECT c.party_id, c.geo_address, c.geo_latitude, c.geo_longitude,
       concat_ws(', ',
         nullif(trim(concat_ws(', ', nullif(trim(p.street), ''), nullif(trim(p.number), ''))), ''),
         nullif(trim(p.district), ''),
         CASE WHEN ci.id IS NULL THEN NULL ELSE ci.name || ' - ' || ci.state_code END,
         CASE WHEN p.postal_code IS NULL THEN NULL ELSE left(p.postal_code, 5) || '-' || right(p.postal_code, 3) END
       )::text AS address,
       (p.street IS NOT NULL AND p.city_id IS NOT NULL)::bool AS address_complete
FROM customers c
JOIN parties p ON p.id = c.party_id
LEFT JOIN cities ci ON ci.id = p.city_id
WHERE c.party_id = @id;

-- name: SetCustomerGeo :exec
UPDATE customers SET geo_address = @geo_address, geo_latitude = @geo_latitude, geo_longitude = @geo_longitude
WHERE party_id = @customer_id;

-- name: GetCustomerDistance :one
SELECT d.*, u.name AS updated_by_name
FROM customer_distances d LEFT JOIN users u ON u.id = d.updated_by
WHERE d.customer_id = @customer_id AND d.unit_id = @unit_id;

-- name: UpsertCustomerDistance :exec
INSERT INTO customer_distances (customer_id, unit_id, km, manual, geo_address, updated_by, updated_at)
VALUES (@customer_id, @unit_id, @km, @manual, sqlc.narg('geo_address'), sqlc.narg('updated_by'), now())
ON CONFLICT (customer_id, unit_id) DO UPDATE
SET km = excluded.km, manual = excluded.manual, geo_address = excluded.geo_address,
    updated_by = excluded.updated_by, updated_at = now();

-- name: DeleteCustomerDistance :exec
DELETE FROM customer_distances WHERE customer_id = @customer_id AND unit_id = @unit_id;

-- name: ListCustomerDistances :many
SELECT u.id AS unit_id, u.name AS unit_name, (u.latitude IS NOT NULL)::bool AS unit_located,
       d.km, d.manual, d.updated_at, d.geo_address, us.name AS updated_by_name
FROM units u
LEFT JOIN customer_distances d ON d.unit_id = u.id AND d.customer_id = @customer_id
LEFT JOIN users us ON us.id = d.updated_by
WHERE u.active
ORDER BY u.is_main DESC, u.name;

-- name: DeleteAutoDistancesForUnit :exec
-- O box mudou de lugar: as distâncias calculadas dele valem mais nada (as corrigidas à mão ficam).
DELETE FROM customer_distances WHERE unit_id = @unit_id AND NOT manual;
