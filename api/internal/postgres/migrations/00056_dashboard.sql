-- +goose Up
-- Painel do gestor (Visão geral): totais de venda, compra, perda e estoque.
-- Fica com o gerente; os outros papéis recebem pela tela de papéis.
INSERT INTO role_permissions (role_id, permission)
SELECT r.id, 'dashboard.view' FROM roles r WHERE r.key = 'manager'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE permission = 'dashboard.view';
