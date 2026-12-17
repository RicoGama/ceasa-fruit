-- +goose Up
-- Aprovar os pedidos de acesso do site: permissão própria, configurável em
-- Papéis e permissões. Começa com o gerente (o administrador pode tudo).
INSERT INTO role_permissions (role_id, permission)
SELECT r.id, 'portal_signups.approve' FROM roles r WHERE r.key = 'manager'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'portal_signups.approve';
