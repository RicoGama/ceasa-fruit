import type { Permission } from '~/types'

// Como as permissões aparecem na tela de papéis: agrupadas por área, com o
// nome do recurso na linha e as ações nas colunas. O catálogo em si (os
// códigos) vem da API; aqui ficam só os textos em português e a arrumação.
//
// Permissão nova na API: o TypeScript reclama aqui embaixo até ela ganhar um
// lugar nesta lista (veja o _everyPermissionListed).

export interface PermissionAction { permission: Permission, label: string }
export interface PermissionResource { label: string, description?: string, actions: PermissionAction[] }
export interface PermissionGroup { label: string, resources: PermissionResource[] }

export const permissionGroups = [
  {
    label: 'Cadastros',
    resources: [
      {
        label: 'Fornecedores',
        actions: [
          { permission: 'suppliers.view', label: 'Ver' },
          { permission: 'suppliers.edit', label: 'Cadastrar e editar' },
        ],
      },
      {
        label: 'Clientes',
        actions: [
          { permission: 'customers.view', label: 'Ver' },
          { permission: 'customers.edit', label: 'Cadastrar e editar' },
        ],
      },
      {
        label: 'Acesso à área do cliente',
        description: 'O acesso mostra os preços de cada cliente. Liberar: aprovar ou recusar os pedidos de cadastro do site e dar, alterar ou desativar acesso no cadastro do cliente. Ver a fila e os acessos: quem vê clientes.',
        actions: [{ permission: 'portal_signups.approve', label: 'Liberar acessos' }],
      },
      {
        label: 'Produtos',
        actions: [
          { permission: 'products.view', label: 'Ver' },
          { permission: 'products.edit', label: 'Cadastrar e editar' },
        ],
      },
    ],
  },
  {
    label: 'Comercial',
    resources: [
      {
        label: 'Painel do gestor',
        description: 'A Visão geral com os números da empresa: cotações, vendas, compras, perdas e estoque por lote, por mês e por box.',
        actions: [{ permission: 'dashboard.view', label: 'Ver' }],
      },
      {
        label: 'Vendas e pedidos',
        description: 'Vender no balcão, anotar pedidos, separar, entregar e cancelar. O desconto máximo fica no próprio papel.',
        actions: [
          { permission: 'sales.view', label: 'Ver' },
          { permission: 'sales.edit', label: 'Vender e movimentar' },
        ],
      },
      {
        label: 'Preços',
        description: 'Publicar o preço do dia e cuidar das tabelas de preço dos clientes. Ver os preços, quem vê as vendas pode.',
        actions: [{ permission: 'prices.edit', label: 'Publicar e alterar' }],
      },
    ],
  },
  {
    label: 'Frota',
    resources: [
      {
        label: 'Frota',
        description: 'Mapa com os caminhões, trajetos, veículos e motoristas',
        actions: [
          { permission: 'fleet.view', label: 'Ver' },
          { permission: 'fleet.edit', label: 'Cadastrar e editar' },
        ],
      },
    ],
  },
  {
    label: 'Estoque',
    resources: [
      {
        label: 'Estoque por lote',
        description: 'Lotes, saldos, validade e pallets. Editar: dar entrada de mercadoria, registrar perda, contar, trocar o lote de local e lançar pallets',
        actions: [
          { permission: 'stock.view', label: 'Ver' },
          { permission: 'stock.edit', label: 'Dar entrada e movimentar' },
          { permission: 'select.classify', label: 'Classificar Faisão Select' },
        ],
      },
      {
        label: 'Compras',
        description: 'Pedidos aos fornecedores (o que vai chegar, o que chegou, o que ficou faltando) e a sugestão de reposição. Fazer: pedir, alterar, fechar e cancelar pedidos',
        actions: [
          { permission: 'purchases.view', label: 'Ver' },
          { permission: 'purchases.edit', label: 'Fazer pedidos' },
        ],
      },
      {
        label: 'Boxes e locais de estoque',
        description: 'Os boxes da empresa e, em cada um, câmaras frias e depósitos, com a faixa de temperatura de cada câmara. Ver, todos podem.',
        actions: [{ permission: 'stock_locations.edit', label: 'Cadastrar e editar' }],
      },
    ],
  },
  {
    label: 'Financeiro',
    resources: [
      {
        label: 'Cheques',
        description: 'Cheques recebidos (carteira) e emitidos: cadastrar, depositar, repassar, dar baixa',
        actions: [
          { permission: 'checks.view', label: 'Ver' },
          { permission: 'checks.edit', label: 'Cadastrar e movimentar' },
        ],
      },
      {
        label: 'Contas a receber',
        description: 'As parcelas das vendas: ver o que está em aberto e vencido, receber e estornar qualquer recebimento',
        actions: [
          { permission: 'receivables.view', label: 'Ver' },
          { permission: 'receivables.edit', label: 'Receber e estornar' },
        ],
      },
      {
        label: 'Caixa',
        description: 'Abrir e fechar o próprio caixa e receber nele, no balcão (só no dia, só no próprio caixa)',
        actions: [{ permission: 'cash.operate', label: 'Operar' }],
      },
      {
        label: 'Limite de crédito',
        description: 'Vender a prazo acima do limite de crédito ou para cliente com parcela vencida, e mudar o limite',
        actions: [{ permission: 'credit.override', label: 'Liberar' }],
      },
      {
        label: 'Condições de pagamento',
        description: 'Prazos de pagamento (à vista, 30 dias, 7/14/21...) usados nas vendas e compras. Ver e escolher, todos podem.',
        actions: [{ permission: 'payment_terms.edit', label: 'Cadastrar e editar' }],
      },
      {
        label: 'Maquininhas e taxas',
        description: 'As maquininhas de cartão e as taxas de cada uma (débito, crédito, parcelado, Pix): quanto desconta e quando o dinheiro cai',
        actions: [{ permission: 'card_fees.edit', label: 'Cadastrar e editar' }],
      },
    ],
  },
  {
    label: 'Fiscal',
    resources: [
      {
        label: 'Notas fiscais',
        description: 'NF-e e NFC-e das vendas: ver; gerar e emitir',
        actions: [
          { permission: 'invoices.view', label: 'Ver' },
          { permission: 'invoices.edit', label: 'Gerar e emitir' },
        ],
      },
      {
        label: 'Configuração fiscal',
        description: 'Ambiente, séries, CSC da NFC-e e as regras de imposto de cada grupo fiscal (com a validação do contador)',
        actions: [{ permission: 'fiscal.edit', label: 'Alterar' }],
      },
    ],
  },
  {
    label: 'Site',
    resources: [
      {
        label: 'Catálogo do site',
        description: 'Os itens que aparecem no site institucional (frutas, exóticas e ovos) e o envio para o site',
        actions: [{ permission: 'site.edit', label: 'Cuidar do catálogo' }],
      },
    ],
  },
  {
    label: 'Administração',
    resources: [
      {
        label: 'Usuários e papéis',
        description: 'Criar usuários, definir papéis e permissões',
        actions: [{ permission: 'users.manage', label: 'Gerenciar' }],
      },
      {
        label: 'Dados da empresa',
        description: 'CNPJ, endereço e dados fiscais',
        actions: [{ permission: 'company.edit', label: 'Alterar' }],
      },
      {
        label: 'Certificado digital',
        description: 'Enviar e trocar o certificado A1, que assina as notas fiscais em nome da empresa',
        actions: [{ permission: 'certificate.manage', label: 'Gerenciar' }],
      },
      {
        label: 'Registro de acessos e alterações',
        description: 'Quem entrou, quando e de onde; e o histórico de tudo o que foi alterado nos cadastros',
        actions: [{ permission: 'audit.view', label: 'Ver' }],
      },
      {
        label: 'Fila de tarefas',
        description: 'Painel técnico dos envios em segundo plano',
        actions: [{ permission: 'queues.view', label: 'Ver' }],
      },
    ],
  },
] as const satisfies readonly PermissionGroup[]

type Listed = (typeof permissionGroups)[number]['resources'][number]['actions'][number]['permission']
// Falha na compilação se alguma permissão da API não estiver na lista acima.
const _everyPermissionListed: Exclude<Permission, Listed> extends never ? true : never = true
void _everyPermissionListed

// Todos os recursos numa lista só (para resumos, como nos cartões de papéis).
export const permissionResources: readonly PermissionResource[] = (permissionGroups as readonly PermissionGroup[]).flatMap(g => g.resources)

// Igual à API (auth.Implies): quem edita também precisa ver.
export const permissionImplies: Partial<Record<Permission, Permission>> = {
  'checks.edit': 'checks.view',
  'sales.edit': 'sales.view',
  'prices.edit': 'sales.view',
  'receivables.edit': 'receivables.view',
  'stock.edit': 'stock.view',
  'select.classify': 'stock.view',
  'purchases.edit': 'purchases.view',
  'invoices.edit': 'invoices.view',
  'suppliers.edit': 'suppliers.view',
  'customers.edit': 'customers.view',
  'portal_signups.approve': 'customers.view',
  'products.edit': 'products.view',
  'fleet.edit': 'fleet.view',
}

// Marca/desmarca respeitando as dependências: marcar "editar" marca "ver";
// desmarcar "ver" desmarca "editar".
export function togglePermission(current: Permission[], p: Permission, on: boolean): Permission[] {
  const set = new Set(current)
  if (on) {
    set.add(p)
    const implied = permissionImplies[p]
    if (implied) set.add(implied)
  }
  else {
    set.delete(p)
    for (const [dependent, required] of Object.entries(permissionImplies)) {
      if (required === p) set.delete(dependent as Permission)
    }
  }
  return [...set]
}
