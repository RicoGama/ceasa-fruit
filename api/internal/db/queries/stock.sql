-- Entradas de mercadoria --------------------------------------------------------

-- name: CreateStockEntry :one
INSERT INTO stock_entries (supplier_id, received_on, purchase_mode, consignment_commission, document_number, notes, created_by)
VALUES (@supplier_id, @received_on, @purchase_mode, sqlc.narg('consignment_commission'), sqlc.narg('document_number'),
        sqlc.narg('notes'), sqlc.narg('created_by'))
RETURNING id;

-- name: GetStockEntry :one
SELECT e.*, p.trade_name AS supplier_trade_name, p.legal_name AS supplier_legal_name, u.name AS created_by_name
FROM stock_entries e
JOIN parties p ON p.id = e.supplier_id
LEFT JOIN users u ON u.id = e.created_by
WHERE e.id = @id;

-- name: ListStockEntries :many
SELECT e.id, e.received_on, e.purchase_mode, e.consignment_commission, e.document_number, e.created_at,
       p.trade_name AS supplier_trade_name, p.legal_name AS supplier_legal_name,
       (SELECT count(*) FROM lots l WHERE l.entry_id = e.id)::int AS lots
FROM stock_entries e JOIN parties p ON p.id = e.supplier_id
ORDER BY e.received_on DESC, e.id DESC
LIMIT sqlc.arg('max_rows')::int;

-- name: GetEntrySupplier :one
-- Fornecedor e a modalidade padrão dele (para a entrada sugerir).
SELECT su.party_id, su.default_purchase_mode, su.consignment_commission, su.status
FROM suppliers su WHERE su.party_id = @id;

-- name: GetStockProduct :one
SELECT id, name, variety, grade, stock_unit, nominal_weight_kg, shelf_life_days, active
FROM products WHERE id = @id;

-- Lotes ---------------------------------------------------------------------------

-- name: CreateLot :one
INSERT INTO lots (entry_id, product_id, location_id, received_on, expires_on, quantity, balance, weight_kg, unit_cost, notes)
VALUES (@entry_id, @product_id, @location_id, @received_on, sqlc.narg('expires_on'), @quantity, @quantity,
        sqlc.narg('weight_kg'), sqlc.narg('unit_cost'), sqlc.narg('notes'))
RETURNING id;

-- name: ListLots :many
-- Lotes com o produto, o fornecedor e o local. only_available = só com saldo.
SELECT l.id, l.entry_id, l.product_id, l.location_id, l.received_on, l.expires_on, l.quantity, l.balance,
       l.weight_kg, l.unit_cost, l.version, l.line, l.parent_lot_id, l.hold_reason, l.priority_reason,
       (SELECT count(*) FROM lot_photos ph WHERE ph.lot_id = l.id)::int AS photos,
       pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade, pr.stock_unit,
       sl.name AS location_name, sl.unit_id, un.name AS unit_name, e.purchase_mode, e.supplier_id,
       p.trade_name AS supplier_trade_name, p.legal_name AS supplier_legal_name
FROM lots l
JOIN products pr ON pr.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
JOIN units un ON un.id = sl.unit_id
JOIN stock_entries e ON e.id = l.entry_id
JOIN parties p ON p.id = e.supplier_id
WHERE (NOT @only_available::boolean OR l.balance > 0)
  AND (sqlc.narg('unit_id')::bigint IS NULL OR sl.unit_id = sqlc.narg('unit_id'))
  AND (sqlc.narg('product_id')::bigint IS NULL OR l.product_id = sqlc.narg('product_id'))
  AND (sqlc.narg('location_id')::bigint IS NULL OR l.location_id = sqlc.narg('location_id'))
  AND (sqlc.narg('entry_id')::bigint IS NULL OR l.entry_id = sqlc.narg('entry_id'))
  AND (sqlc.narg('line')::text IS NULL OR l.line = sqlc.narg('line'))
  AND (sqlc.narg('search')::text IS NULL
       OR l.id::text = ltrim(upper(sqlc.narg('search')), 'L')
       OR unaccent(pr.name || ' ' || coalesce(pr.variety, '') || ' ' || coalesce(p.trade_name, '') || ' ' || p.legal_name)
          ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
ORDER BY lower(pr.name), (l.priority_reason IS NULL), l.expires_on NULLS LAST, l.received_on, l.id
LIMIT sqlc.arg('max_rows')::int;

-- name: GetLot :one
SELECT l.*, pr.name AS product_name, pr.variety AS product_variety, pr.grade AS product_grade, pr.stock_unit,
       sl.name AS location_name, sl.unit_id, un.name AS unit_name, e.purchase_mode, e.consignment_commission, e.supplier_id,
       e.document_number, p.trade_name AS supplier_trade_name, p.legal_name AS supplier_legal_name,
       hu.name AS held_by_name
FROM lots l
LEFT JOIN users hu ON hu.id = l.held_by
JOIN products pr ON pr.id = l.product_id
JOIN stock_locations sl ON sl.id = l.location_id
JOIN units un ON un.id = sl.unit_id
JOIN stock_entries e ON e.id = l.entry_id
JOIN parties p ON p.id = e.supplier_id
WHERE l.id = @id;

-- name: LockProductLots :many
-- Trava os lotes com saldo de um produto numa linha (o item convencional sai
-- de lote convencional; o Select, de lote Select), sempre na ordem do id
-- (assim duas separações ao mesmo tempo não se travam uma à outra). Só os
-- lotes do box da venda, e nunca os em avaliação.
SELECT id, balance, received_on, expires_on, location_id, (priority_reason IS NOT NULL)::boolean AS priority
FROM lots WHERE product_id = @product_id AND balance > 0 AND line = @line AND hold_reason IS NULL
  AND location_id IN (SELECT sl.id FROM stock_locations sl WHERE sl.unit_id = @unit_id)
ORDER BY id
FOR UPDATE;

-- name: LockLot :one
SELECT id, product_id, balance, version, line, parent_lot_id FROM lots WHERE id = @id FOR UPDATE;

-- name: LockLots :many
SELECT id, balance FROM lots WHERE id = ANY (@ids::bigint[]) ORDER BY id FOR UPDATE;

-- name: AddLotBalance :exec
UPDATE lots SET balance = balance + @delta::quantity_amount, updated_at = now() WHERE id = @id;

-- name: SetLotLocation :execrows
UPDATE lots SET location_id = @location_id, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: CreateStockMovement :exec
INSERT INTO stock_movements (lot_id, kind, quantity, reason, sale_id, notes, created_by, related_lot_id, transfer_id)
VALUES (@lot_id, @kind, @quantity, sqlc.narg('reason'), sqlc.narg('sale_id'), sqlc.narg('notes'), sqlc.narg('created_by'),
        sqlc.narg('related_lot_id'), sqlc.narg('transfer_id'));

-- name: ListLotMovements :many
SELECT m.id, m.kind, m.quantity, m.reason, m.sale_id, m.notes, m.created_at, u.name AS created_by_name, s.number AS sale_number,
       m.related_lot_id, m.transfer_id
FROM stock_movements m
LEFT JOIN users u ON u.id = m.created_by
LEFT JOIN sales s ON s.id = m.sale_id
WHERE m.lot_id = @lot_id
ORDER BY m.created_at, m.id;

-- Resumo por produto ---------------------------------------------------------------

-- name: StockByProduct :many
-- Saldo de cada produto ativo, o lote mais antigo, o que vence primeiro e o
-- que já está prometido em pedidos confirmados (ainda sem baixa). unit_id
-- vazio = todos os boxes somados.
SELECT pr.id, pr.name, pr.variety, pr.grade, pr.stock_unit, pr.category, pr.shelf_life_days, pr.select_eligible,
       coalesce(sum(l.balance) FILTER (WHERE l.line = 'conventional'), 0)::quantity_amount AS balance,
       coalesce(sum(l.balance) FILTER (WHERE l.line = 'select'), 0)::quantity_amount AS select_balance,
       coalesce(sum(l.balance) FILTER (WHERE l.line = 'conventional' AND l.hold_reason IS NOT NULL), 0)::quantity_amount AS held,
       count(l.id)::int AS lots,
       coalesce(min(l.received_on), '0001-01-01')::date AS oldest_received,
       coalesce(min(l.expires_on), '0001-01-01')::date AS next_expiry,
       coalesce((SELECT sum(i.stock_quantity) FROM sale_items i JOIN sales s ON s.id = i.sale_id
                 WHERE i.product_id = pr.id AND i.line = 'conventional' AND s.status = 'confirmed'
                   AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))), 0)::quantity_amount AS reserved,
       coalesce((SELECT sum(i.stock_quantity) FROM sale_items i JOIN sales s ON s.id = i.sale_id
                 WHERE i.product_id = pr.id AND i.line = 'select' AND s.status = 'confirmed'
                   AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))), 0)::quantity_amount AS select_reserved
FROM products pr
LEFT JOIN lots l ON l.product_id = pr.id AND l.balance > 0
  AND (sqlc.narg('unit_id')::bigint IS NULL
       OR l.location_id IN (SELECT sl.id FROM stock_locations sl WHERE sl.unit_id = sqlc.narg('unit_id')))
WHERE pr.active
  AND (sqlc.narg('search')::text IS NULL
       OR unaccent(pr.name || ' ' || coalesce(pr.variety, '') || ' ' || coalesce(pr.grade, '')) ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%')
GROUP BY pr.id
ORDER BY (count(l.id) = 0), min(l.expires_on) NULLS LAST, lower(pr.name);

-- name: ProductAvailability :one
-- unit_id vazio = todos os boxes somados. Lote em avaliação não conta.
SELECT coalesce((SELECT sum(l.balance) FROM lots l WHERE l.product_id = sqlc.arg('product_id')::bigint AND l.balance > 0
                    AND l.line = sqlc.arg('line')::text AND l.hold_reason IS NULL
                    AND (sqlc.narg('unit_id')::bigint IS NULL
                         OR l.location_id IN (SELECT sl.id FROM stock_locations sl WHERE sl.unit_id = sqlc.narg('unit_id')))),
                0)::quantity_amount AS balance,
       coalesce((SELECT sum(i.stock_quantity) FROM sale_items i JOIN sales s ON s.id = i.sale_id
                 WHERE i.product_id = sqlc.arg('product_id')::bigint AND i.line = sqlc.arg('line')::text AND s.status = 'confirmed'
                   AND (sqlc.narg('unit_id')::bigint IS NULL OR s.unit_id = sqlc.narg('unit_id'))
                   AND s.id IS DISTINCT FROM sqlc.narg('exclude_sale_id')::bigint), 0)::quantity_amount AS reserved;

-- Baixa da venda ---------------------------------------------------------------------

-- name: CreateSaleItemLot :exec
INSERT INTO sale_item_lots (sale_item_id, lot_id, quantity) VALUES (@sale_item_id, @lot_id, @quantity);

-- name: ListSaleLots :many
-- De que lotes saiu a venda.
SELECT sil.id, sil.sale_item_id, sil.lot_id, sil.quantity, l.received_on, l.location_id, sl.name AS location_name
FROM sale_item_lots sil
JOIN sale_items i ON i.id = sil.sale_item_id
JOIN lots l ON l.id = sil.lot_id
JOIN stock_locations sl ON sl.id = l.location_id
WHERE i.sale_id = @sale_id
ORDER BY i.position, sil.id;

-- name: DeleteSaleLots :exec
DELETE FROM sale_item_lots WHERE sale_item_id IN (SELECT id FROM sale_items WHERE sale_id = @sale_id);

-- name: ListSaleStockItems :many
-- Os itens da venda com a quantidade em estoque (para a baixa).
-- Ordem: produto, linha (a mesma em que os lotes são travados).
SELECT id, product_id, line, stock_quantity, position FROM sale_items WHERE sale_id = @sale_id ORDER BY product_id, line, position;

-- name: AuditLotNames :many
SELECT l.id, ('Lote L' || l.id || ' · ' || pr.name)::text AS name
FROM lots l JOIN products pr ON pr.id = l.product_id WHERE l.id = ANY (@ids::bigint[]);

-- name: AuditStockEntryNames :many
SELECT e.id, ('Entrada de ' || coalesce(p.trade_name, p.legal_name) || ' · ' || to_char(e.received_on, 'DD/MM/YYYY'))::text AS name
FROM stock_entries e JOIN parties p ON p.id = e.supplier_id WHERE e.id = ANY (@ids::bigint[]);

-- Cores do dia -------------------------------------------------------------------

-- name: ListDayColors :many
SELECT weekday, name, color FROM day_colors ORDER BY weekday;

-- name: UpdateDayColor :execrows
UPDATE day_colors SET name = @name, color = @color, updated_at = now()
WHERE weekday = @weekday AND (name, color) IS DISTINCT FROM (@name::text, @color::char(7));

-- name: AuditDayColorNames :many
SELECT weekday::bigint AS id,
       ('Cor de ' || (ARRAY['domingo','segunda','terça','quarta','quinta','sexta','sábado'])[weekday + 1])::text AS name
FROM day_colors WHERE weekday = ANY (@ids::bigint[]);

-- Faisão Select: classificação de parte de um lote ---------------------------------

-- name: GetProductSelect :one
SELECT select_eligible, select_criteria FROM products WHERE id = @id;

-- name: GetSelectLotOf :one
-- O lote Select de um lote de origem (travado), se já existir.
SELECT id, balance FROM lots WHERE parent_lot_id = @parent_lot_id FOR UPDATE;

-- name: CreateSelectLot :one
-- O lote Select nasce do de origem: mesma entrada, produto, local, datas e
-- custo; o peso acompanha a proporção das caixas.
INSERT INTO lots (entry_id, product_id, location_id, received_on, expires_on, quantity, balance, weight_kg, unit_cost,
                  line, parent_lot_id)
SELECT src.entry_id, src.product_id, src.location_id, src.received_on, src.expires_on,
       @quantity::quantity_amount, @quantity::quantity_amount,
       CASE WHEN src.weight_kg IS NULL THEN NULL ELSE round(src.weight_kg / src.quantity * @quantity::quantity_amount, 3) END,
       src.unit_cost, 'select', src.id
FROM lots src WHERE src.id = sqlc.arg('parent_lot_id')::bigint
RETURNING lots.id;

-- name: AddSelectLotQuantity :exec
-- Classificar mais caixas do mesmo lote de origem soma no lote Select.
UPDATE lots s
SET quantity = s.quantity + @quantity::quantity_amount, balance = s.balance + @quantity::quantity_amount,
    weight_kg = CASE WHEN p.weight_kg IS NULL THEN s.weight_kg
                     ELSE coalesce(s.weight_kg, 0) + round(p.weight_kg / p.quantity * @quantity::quantity_amount, 3) END,
    updated_at = now()
FROM lots p
WHERE s.id = sqlc.arg('select_lot_id')::bigint AND p.id = s.parent_lot_id;

-- name: CreateSelectClassification :exec
INSERT INTO select_classifications (lot_id, select_lot_id, direction, quantity, criteria, notes, created_by)
VALUES (@lot_id, @select_lot_id, @direction, @quantity, @criteria::text[], sqlc.narg('notes'), sqlc.narg('created_by'));

-- name: ListLotClassifications :many
-- As classificações de um lote (de origem ou Select).
SELECT c.id, c.lot_id, c.select_lot_id, c.direction, c.quantity, c.criteria, c.notes, c.created_at, u.name AS created_by_name
FROM select_classifications c
LEFT JOIN users u ON u.id = c.created_by
WHERE c.lot_id = @lot_id OR c.select_lot_id = @lot_id
ORDER BY c.created_at, c.id;

-- name: GetSelectLotOfRead :one
-- O lote Select de um lote de origem (só leitura, para mostrar).
SELECT id, balance FROM lots WHERE parent_lot_id = @parent_lot_id;

-- name: GetLotLine :one
-- De que produto e linha é um lote (sem travar: só para a mensagem de erro).
SELECT product_id, line FROM lots WHERE id = @id;

-- name: GetSaleUnit :one
SELECT unit_id FROM sales WHERE id = @id;

-- name: GetLocationUnit :one
SELECT unit_id FROM stock_locations WHERE id = @id;
