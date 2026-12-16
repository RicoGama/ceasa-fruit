// Trilha de navegação (breadcrumb) de cada tela, num lugar só.
//
// Cada regra casa o caminho da URL e devolve os níveis acima da tela atual.
// O último nível é a própria tela; quando o nome dela vem do banco (ex.: o
// nome do fornecedor), a página passa esse nome em <AppNavbar :title="...">.
// Níveis sem "to" são só agrupadores (como as seções do menu lateral).

export interface Crumb {
  label: string
  to?: string
  icon?: string
}

const home: Crumb = { label: 'Início', to: '/app', icon: 'i-lucide-house' }
const registries: Crumb = { label: 'Cadastros' }
const admin: Crumb = { label: 'Administração' }
const suppliers: Crumb = { label: 'Fornecedores', to: '/app/suppliers' }
const products: Crumb = { label: 'Produtos', to: '/app/products' }
const customers: Crumb = { label: 'Clientes', to: '/app/customers' }
const fleet: Crumb = { label: 'Frota', to: '/app/fleet' }
const sales: Crumb = { label: 'Vendas e pedidos', to: '/app/sales' }
const roles: Crumb = { label: 'Papéis e permissões', to: '/app/settings/roles' }

const rules: [RegExp, Crumb[]][] = [
  [/^\/app\/?$/, [{ ...home, label: 'Visão geral' }]],
  [/^\/app\/suppliers\/?$/, [home, registries, { label: 'Fornecedores' }]],
  [/^\/app\/suppliers\/new$/, [home, registries, suppliers, { label: 'Novo fornecedor' }]],
  [/^\/app\/suppliers\/[^/]+$/, [home, registries, suppliers, { label: 'Fornecedor' }]],
  [/^\/app\/customers\/?$/, [home, registries, { label: 'Clientes' }]],
  [/^\/app\/customers\/new$/, [home, registries, customers, { label: 'Novo cliente' }]],
  [/^\/app\/customers\/[^/]+$/, [home, registries, customers, { label: 'Cliente' }]],
  [/^\/app\/fleet\/?$/, [home, { label: 'Frota' }, { label: 'Mapa da frota' }]],
  [/^\/app\/fleet\/vehicles$/, [home, fleet, { label: 'Veículos' }]],
  [/^\/app\/fleet\/drivers$/, [home, fleet, { label: 'Motoristas' }]],
  [/^\/app\/products\/?$/, [home, registries, { label: 'Produtos' }]],
  [/^\/app\/products\/new$/, [home, registries, products, { label: 'Novo produto' }]],
  [/^\/app\/products\/[^/]+$/, [home, registries, products, { label: 'Produto' }]],
  [/^\/app\/settings\/users$/, [home, admin, { label: 'Usuários' }]],
  [/^\/app\/settings\/company$/, [home, admin, { label: 'Dados da empresa' }]],
  [/^\/app\/settings\/certificate$/, [home, admin, { label: 'Certificado digital' }]],
  [/^\/app\/settings\/banks$/, [home, admin, { label: 'Bancos' }]],
  [/^\/app\/settings\/payment-terms$/, [home, admin, { label: 'Condições de pagamento' }]],
  [/^\/app\/settings\/day-colors$/, [home, admin, { label: 'Cores do dia' }]],
  [/^\/app\/settings\/fiscal$/, [home, admin, { label: 'Configuração fiscal' }]],
  [/^\/app\/settings\/delivery$/, [home, admin, { label: 'Entrega e frete' }]],
  [/^\/app\/settings\/stock-locations$/, [home, admin, { label: 'Boxes e locais de estoque' }]],
  [/^\/app\/settings\/site$/, [home, admin, { label: 'Catálogo do site' }]],
  [/^\/app\/settings\/card-fees$/, [home, admin, { label: 'Maquininhas e taxas' }]],
  [/^\/app\/sales\/?$/, [home, { label: 'Comercial' }, { label: 'Vendas e pedidos' }]],
  [/^\/app\/stock\/?$/, [home, { label: 'Comercial' }, { label: 'Estoque por lote' }]],
  [/^\/app\/stock\/pallets$/, [home, { label: 'Comercial' }, { label: 'Pallets' }]],
  [/^\/app\/stock\/transfers\/?$/, [home, { label: 'Comercial' }, { label: 'Transferências entre boxes' }]],
  [/^\/app\/stock\/transfers\/new$/, [home, { label: 'Transferências entre boxes', to: '/app/stock/transfers' }, { label: 'Nova transferência' }]],
  [/^\/app\/stock\/entries\/new$/, [home, { label: 'Estoque por lote', to: '/app/stock' }, { label: 'Entrada de mercadoria' }]],
  [/^\/app\/stock\/entries\/[^/]+$/, [home, { label: 'Estoque por lote', to: '/app/stock' }, { label: 'Entrada' }]],
  [/^\/app\/sales\/prices$/, [home, { label: 'Comercial' }, { label: 'Preço do dia' }]],
  [/^\/app\/sales\/price-tables$/, [home, { label: 'Comercial' }, { label: 'Tabelas de preço' }]],
  [/^\/app\/sales\/new$/, [home, sales, { label: 'Nova venda' }]],
  [/^\/app\/sales\/web-orders$/, [home, { label: 'Comercial' }, { label: 'Pedidos do site' }]],
  [/^\/app\/sales\/inbox$/, [home, { label: 'Comercial' }, { label: 'Caixa de pedidos' }]],
  [/^\/app\/sales\/shortages$/, [home, { label: 'Comercial' }, { label: 'Pedidos com falta' }]],
  [/^\/app\/purchases\/?$/, [home, { label: 'Compras' }, { label: 'Pedidos de compra' }]],
  [/^\/app\/purchases\/new$/, [home, { label: 'Pedidos de compra', to: '/app/purchases' }, { label: 'Novo pedido' }]],
  [/^\/app\/purchases\/replenishment$/, [home, { label: 'Compras' }, { label: 'Reposição' }]],
  [/^\/app\/purchases\/\d+\/edit$/, [home, { label: 'Pedidos de compra', to: '/app/purchases' }, { label: 'Alterar pedido' }]],
  [/^\/app\/purchases\/\d+$/, [home, { label: 'Pedidos de compra', to: '/app/purchases' }, { label: 'Pedido' }]],
  [/^\/app\/sales\/maps$/, [home, { label: 'Comercial' }, { label: 'Mapas de lojas' }]],
  [/^\/app\/sales\/maps\/new$/, [home, { label: 'Mapas de lojas', to: '/app/sales/maps' }, { label: 'Novo mapa' }]],
  [/^\/app\/sales\/maps\/\d+$/, [home, { label: 'Mapas de lojas', to: '/app/sales/maps' }, { label: 'Mapa' }]],
  [/^\/app\/sales\/[^/]+$/, [home, sales, { label: 'Alterar venda' }]],
  [/^\/app\/finance\/receivables$/, [home, { label: 'Financeiro' }, { label: 'Contas a receber' }]],
  [/^\/app\/finance\/card-settlements$/, [home, { label: 'Financeiro' }, { label: 'Cartões a receber' }]],
  [/^\/app\/finance\/cash$/, [home, { label: 'Financeiro' }, { label: 'Caixa' }]],
  [/^\/app\/fiscal\/invoices$/, [home, { label: 'Financeiro' }, { label: 'Notas fiscais' }]],
  [/^\/app\/finance\/checks$/, [home, { label: 'Financeiro' }, { label: 'Cheques' }]],
  [/^\/app\/settings\/changes$/, [home, admin, { label: 'Histórico de alterações' }]],
  [/^\/app\/settings\/access$/, [home, admin, { label: 'Registro de acessos' }]],
  [/^\/app\/settings\/roles\/?$/, [home, admin, { label: 'Papéis e permissões' }]],
  [/^\/app\/settings\/roles\/new$/, [home, admin, roles, { label: 'Novo papel' }]],
  [/^\/app\/settings\/roles\/[^/]+$/, [home, admin, roles, { label: 'Papel' }]],
]

// breadcrumbTrail('/app/suppliers/42', 'Sítio do Zé')
//   -> Início / Cadastros / Fornecedores / Sítio do Zé
export function breadcrumbTrail(path: string, title?: string): Crumb[] {
  const rule = rules.find(([re]) => re.test(path))
  const trail = rule ? rule[1].map(c => ({ ...c })) : [home]
  const current = trail[trail.length - 1]!
  if (title) current.label = title
  delete current.to // a tela atual não é link
  return trail
}

// O nível "pai" com link (para o botão voltar no celular).
export function breadcrumbParent(trail: Crumb[]): Crumb | undefined {
  return trail.slice(0, -1).reverse().find(c => c.to)
}
