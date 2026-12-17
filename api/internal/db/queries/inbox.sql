-- Caixa de entrada de pedidos ----------------------------------------------------

-- name: CreateInboxOrder :one
INSERT INTO inbox_orders (source, customer_id, sender_name, sender_email, sender_phone, forwarded_by,
                          subject, body, message_id, received_at, created_by)
VALUES (@source, sqlc.narg('customer_id'), sqlc.narg('sender_name'), sqlc.narg('sender_email'),
        sqlc.narg('sender_phone'), sqlc.narg('forwarded_by'), sqlc.narg('subject'), sqlc.narg('body'),
        sqlc.narg('message_id'), @received_at, sqlc.narg('created_by'))
ON CONFLICT (message_id) DO NOTHING
RETURNING id;

-- name: AddInboxAttachment :one
INSERT INTO inbox_attachments (order_id, filename, content_type, size_bytes, data)
VALUES (@order_id, @filename, @content_type, @size_bytes, @data)
RETURNING id;

-- name: AddInboxEvent :exec
INSERT INTO inbox_events (order_id, kind, note, user_id)
VALUES (@order_id, @kind, sqlc.narg('note'), sqlc.narg('user_id'));

-- name: GetInboxOrder :one
SELECT o.*, p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name, p.document AS customer_document,
       au.name AS assigned_name, cu.name AS created_by_name,
       s.number AS sale_number, s.status AS sale_status
FROM inbox_orders o
LEFT JOIN parties p ON p.id = o.customer_id
LEFT JOIN users au ON au.id = o.assigned_to
LEFT JOIN users cu ON cu.id = o.created_by
LEFT JOIN sales s ON s.id = o.sale_id
WHERE o.id = @id;

-- name: LockInboxOrder :one
SELECT o.id, o.source, o.status, o.version, o.customer_id, o.sale_id, o.assigned_to, o.web_order_id, s.status AS sale_status
FROM inbox_orders o
LEFT JOIN sales s ON s.id = o.sale_id
WHERE o.id = @id
FOR UPDATE OF o;

-- name: ListInboxOrders :many
-- status "open" = novos e em atendimento.
SELECT o.id, o.source, o.status, o.customer_id, o.sender_name, o.sender_email, o.sender_phone, o.subject,
       coalesce(left(o.body, 300), '')::text AS snippet, o.received_at, o.assigned_to, o.web_order_id, o.sale_id, o.version,
       p.trade_name AS customer_trade_name, p.legal_name AS customer_legal_name, au.name AS assigned_name,
       s.number AS sale_number, s.status AS sale_status,
       (SELECT count(*) FROM inbox_attachments a WHERE a.order_id = o.id)::int AS attachments
FROM inbox_orders o
LEFT JOIN parties p ON p.id = o.customer_id
LEFT JOIN users au ON au.id = o.assigned_to
LEFT JOIN sales s ON s.id = o.sale_id
WHERE (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status') = 'open' AND o.status IN ('new', 'in_progress'))
       OR o.status = sqlc.narg('status'))
  AND (sqlc.narg('source')::text IS NULL OR o.source = sqlc.narg('source'))
  AND (sqlc.narg('assigned_to')::bigint IS NULL OR o.assigned_to = sqlc.narg('assigned_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR unaccent(coalesce(p.trade_name, '') || ' ' || coalesce(p.legal_name, '') || ' ' || coalesce(o.sender_name, '')
                   || ' ' || coalesce(o.sender_email, '') || ' ' || coalesce(o.subject, '') || ' ' || coalesce(o.body, ''))
          ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%'
       OR o.id::text = sqlc.narg('search'))
ORDER BY o.received_at DESC, o.id DESC
LIMIT sqlc.arg('max_rows')::int OFFSET sqlc.arg('skip')::int;

-- name: CountInboxOrders :one
SELECT count(*)::int
FROM inbox_orders o
LEFT JOIN parties p ON p.id = o.customer_id
WHERE (sqlc.narg('status')::text IS NULL
       OR (sqlc.narg('status') = 'open' AND o.status IN ('new', 'in_progress'))
       OR o.status = sqlc.narg('status'))
  AND (sqlc.narg('source')::text IS NULL OR o.source = sqlc.narg('source'))
  AND (sqlc.narg('assigned_to')::bigint IS NULL OR o.assigned_to = sqlc.narg('assigned_to'))
  AND (sqlc.narg('search')::text IS NULL
       OR unaccent(coalesce(p.trade_name, '') || ' ' || coalesce(p.legal_name, '') || ' ' || coalesce(o.sender_name, '')
                   || ' ' || coalesce(o.sender_email, '') || ' ' || coalesce(o.subject, '') || ' ' || coalesce(o.body, ''))
          ILIKE '%' || like_escape(unaccent(sqlc.narg('search'))) || '%'
       OR o.id::text = sqlc.narg('search'));

-- name: InboxCounters :one
-- O selo no menu: os novos (ninguém pegou) e os que a pessoa está atendendo.
SELECT count(*) FILTER (WHERE status = 'new')::int AS new_count,
       count(*) FILTER (WHERE status = 'in_progress' AND assigned_to = sqlc.narg('user_id'))::int AS mine_count
FROM inbox_orders WHERE status IN ('new', 'in_progress');

-- name: SetInboxAssignment :execrows
UPDATE inbox_orders
SET status = @status, assigned_to = sqlc.narg('assigned_to'),
    assigned_at = CASE WHEN sqlc.narg('assigned_to')::bigint IS NULL THEN NULL ELSE now() END,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: SetInboxCustomer :execrows
UPDATE inbox_orders SET customer_id = sqlc.narg('customer_id'), version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: ConvertInboxOrder :exec
UPDATE inbox_orders
SET status = 'converted', sale_id = @sale_id, customer_id = coalesce(sqlc.narg('customer_id'), customer_id),
    assigned_to = coalesce(assigned_to, sqlc.narg('user_id')), assigned_at = coalesce(assigned_at, now()),
    version = version + 1, updated_at = now()
WHERE id = @id;

-- name: DiscardInboxOrder :execrows
UPDATE inbox_orders SET status = 'discarded', discard_reason = @reason, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: ReopenInboxOrder :execrows
UPDATE inbox_orders
SET status = 'new', discard_reason = NULL, sale_id = NULL, store_order_id = NULL, assigned_to = NULL, assigned_at = NULL,
    version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: TouchInboxOrder :execrows
-- Uma anotação também conta como alteração (a versão sobe).
UPDATE inbox_orders SET version = version + 1, updated_at = now() WHERE id = @id AND version = @version;

-- name: ListInboxAttachments :many
SELECT id, order_id, filename, content_type, size_bytes, created_at
FROM inbox_attachments WHERE order_id = @order_id ORDER BY id;

-- name: GetInboxAttachment :one
SELECT * FROM inbox_attachments WHERE id = @id AND order_id = @order_id;

-- name: ListInboxEvents :many
SELECT e.id, e.kind, e.note, e.created_at, u.name AS user_name
FROM inbox_events e
LEFT JOIN users u ON u.id = e.user_id
WHERE e.order_id = @order_id
ORDER BY e.created_at, e.id;

-- name: ListSaleStatusChanges :many
-- A linha do tempo depois que o pedido virou venda: cada mudança de situação
-- da venda (registro de alterações), mais as notas fiscais.
SELECT a.occurred_at, (a.changes -> 'status' ->> 1)::text AS status, u.name AS user_name
FROM audit_log a
LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.entity_type = 'sale' AND a.entity_id = @sale_id AND a.table_name = 'sales'
  AND a.action = 'U' AND a.changes ? 'status'
ORDER BY a.occurred_at, a.id;

-- name: ListSaleInvoicesForTimeline :many
SELECT id, model, series, number, status, authorized_at, updated_at
FROM invoices WHERE sale_id = @sale_id ORDER BY id;

-- Leitura do e-mail ----------------------------------------------------------------

-- name: GetInboxMailState :one
SELECT * FROM inbox_mail_state WHERE id = 1;

-- name: SetInboxMailPosition :exec
UPDATE inbox_mail_state SET mailbox = @mailbox, uid_validity = @uid_validity, last_uid = @last_uid WHERE id = 1;

-- name: SetInboxMailChecked :exec
UPDATE inbox_mail_state
SET last_checked_at = now(),
    last_success_at = CASE WHEN sqlc.narg('error')::text IS NULL THEN now() ELSE last_success_at END,
    last_error = sqlc.narg('error'),
    imported = imported + @imported
WHERE id = 1;

-- name: FindCustomersByEmail :many
-- O remetente do e-mail no cadastro: e-mail da pessoa ou de um contato dela.
SELECT DISTINCT c.party_id
FROM customers c
JOIN parties p ON p.id = c.party_id
WHERE c.status <> 'inactive'
  AND (lower(p.email) = lower(@email)
       OR EXISTS (SELECT 1 FROM party_contacts pc WHERE pc.party_id = p.id AND lower(pc.email) = lower(@email)))
LIMIT 2;

-- name: IsStaffEmail :one
SELECT EXISTS (SELECT 1 FROM users WHERE email = lower(@email))::bool;

-- name: InboxOrderForSale :one
SELECT id FROM inbox_orders WHERE sale_id = @sale_id;

-- name: InboxCustomerName :one
SELECT coalesce(p.trade_name, p.legal_name)::text FROM customers c JOIN parties p ON p.id = c.party_id WHERE c.party_id = @id;

-- name: AuditInboxOrderNames :many
SELECT o.id, ('Pedido recebido nº ' || o.id || coalesce(' · ' || coalesce(p.trade_name, p.legal_name), coalesce(' · ' || o.sender_email, '')))::text AS name
FROM inbox_orders o LEFT JOIN parties p ON p.id = o.customer_id
WHERE o.id = ANY (@ids::bigint[]);

-- name: FindCustomersByPhone :many
-- O telefone informado no site, só os dígitos (com ou sem DDD 55).
SELECT DISTINCT c.party_id
FROM customers c
JOIN parties p ON p.id = c.party_id
WHERE c.status <> 'inactive'
  AND length(@digits::text) >= 10
  AND right(regexp_replace(coalesce(p.phone, ''), '\D', '', 'g'), 11) = right(@digits::text, 11)
LIMIT 2;
