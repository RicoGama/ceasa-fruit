// Textos em português para os valores que a API usa em inglês (enums).
// Um lugar só para todas as telas usarem os mesmos nomes.

export const taxRegimeLabels = {
  simples: 'Simples Nacional',
  presumido: 'Lucro Presumido',
  real: 'Lucro Real',
} as const

// --- Produtos -------------------------------------------------------------------

export const productCategoryLabels = {
  fruit: 'Fruta',
  vegetable: 'Legume',
  leafy: 'Verdura',
  egg: 'Ovos',
  other: 'Outros',
} as const

// --- Site (catálogo enviado para a VPS) --------------------------------------------

export const siteCategoryLabels = {
  fruit: 'Frutas',
  exotic: 'Frutas exóticas',
  egg: 'Ovos',
} as const

// Ordem dos produtos no site.
export const siteSortLabels = {
  manual: 'Manual (setas)',
  name: 'Nome (A a Z)',
} as const

export const siteLineLabels = {
  faisaozinho: 'Maçãs Faisãozinho',
  select: 'Faisão Select',
} as const

export const productCategoryColors = {
  fruit: 'warning',
  vegetable: 'success',
  leafy: 'primary',
  egg: 'neutral',
  other: 'neutral',
} as const

// Unidade de estoque: o que se CONTA no box.
export const stockUnitLabels = {
  box: 'Caixa',
  kg: 'Quilo (kg)',
  unit: 'Unidade',
  dozen: 'Dúzia',
  bag: 'Saco',
  bunch: 'Maço',
  tray: 'Bandeja',
  pack: 'Pacote',
} as const

// Abreviações para listas e etiquetas ("18 kg por cx").
export const stockUnitShort = {
  box: 'cx',
  kg: 'kg',
  unit: 'un',
  dozen: 'dz',
  bag: 'sc',
  bunch: 'mç',
  tray: 'bdj',
  pack: 'pct',
} as const

// Origem da mercadoria na NF-e (tabela oficial, resumida).
export const productOriginLabels: Record<number, string> = {
  0: '0 - Nacional',
  1: '1 - Estrangeira, importação direta',
  2: '2 - Estrangeira, comprada no mercado interno',
  3: '3 - Nacional, com mais de 40% de conteúdo importado',
  4: '4 - Nacional, processo produtivo básico',
  5: '5 - Nacional, até 40% de conteúdo importado',
  6: '6 - Estrangeira, importação direta, sem similar nacional',
  7: '7 - Estrangeira, mercado interno, sem similar nacional',
  8: '8 - Nacional, mais de 70% de conteúdo importado',
}

export const personTypeLabels = {
  company: 'Pessoa jurídica',
  individual: 'Pessoa física',
} as const

export const supplierTypeLabels = {
  producer: 'Produtor rural',
  wholesaler: 'Atacadista / comerciante',
  cooperative: 'Cooperativa',
  importer: 'Importador',
  other: 'Outro',
} as const

// Quem compra no box.
export const customerTypeLabels = {
  retailer: 'Varejão / sacolão / hortifrúti',
  supermarket: 'Supermercado',
  restaurant: 'Restaurante / lanchonete',
  street_vendor: 'Feirante / ambulante',
  wholesaler: 'Atacadista / outro box',
  institutional: 'Instituição (escola, hospital...)',
  consumer: 'Consumidor final',
  other: 'Outro',
} as const

export const purchaseModeLabels = {
  direct: 'Compra direta',
  consignment: 'Consignação',
} as const

// Situação de fornecedor e de cliente (os mesmos três valores).
export const supplierStatusLabels = {
  active: 'Ativo',
  inactive: 'Inativo',
  blocked: 'Bloqueado',
} as const

export const supplierStatusColors = {
  active: 'success',
  inactive: 'neutral',
  blocked: 'error',
} as const

export const taxpayerTypeLabels = {
  non_taxpayer: 'Não contribuinte',
  exempt: 'Contribuinte isento',
  taxpayer: 'Contribuinte do ICMS',
} as const

export const pixKeyTypeLabels = {
  cpf: 'CPF',
  cnpj: 'CNPJ',
  email: 'E-mail',
  phone: 'Telefone',
  random: 'Chave aleatória',
} as const

export const bankAccountTypeLabels = {
  checking: 'Conta corrente',
  savings: 'Poupança',
  payment: 'Conta de pagamento',
} as const

// Transforma { valor: 'Rótulo' } na lista que os USelect esperam.
export function toOptions<T extends Record<string, string>>(labels: T) {
  return Object.entries(labels).map(([value, label]) => ({ value: value as keyof T & string, label }))
}

// --- Frota ---------------------------------------------------------------------
// Cheques: situação, movimentações e alíneas de devolução.
export const checkStatusLabels = {
  in_hand: 'Em carteira',
  deposited: 'Depositado',
  cleared: 'Compensado',
  returned: 'Devolvido',
  passed_on: 'Repassado',
  redeemed: 'Resgatado pelo cliente',
  cancelled: 'Cancelado',
  issued: 'Emitido',
} as const

export const checkMovementLabels = {
  register: 'Cadastrado',
  deposit: 'Depositado',
  clear: 'Compensado',
  return: 'Devolvido',
  pass_on: 'Repassado ao fornecedor',
  redeem: 'Resgatado pelo cliente',
  cancel: 'Cancelado',
} as const

// Botões das movimentações (o verbo).
export const checkActionLabels = {
  deposit: 'Depositar',
  clear: 'Compensou',
  return: 'Voltou (devolvido)',
  pass_on: 'Repassar a fornecedor',
  redeem: 'Cliente resgatou',
  cancel: 'Cancelar',
} as const

// Alíneas de devolução mais comuns (Banco Central).
export const checkReturnReasonLabels = {
  11: '11 · Sem fundos (1ª apresentação)',
  12: '12 · Sem fundos (2ª apresentação)',
  13: '13 · Conta encerrada',
  14: '14 · Prática espúria',
  20: '20 · Folha cancelada pelo correntista',
  21: '21 · Contra-ordem ou sustação',
  22: '22 · Divergência ou falta de assinatura',
  25: '25 · Talonário cancelado pelo banco',
  28: '28 · Sustação por furto ou roubo',
  31: '31 · Erro formal (data, valor por extenso...)',
  35: '35 · Cheque fraudado',
  44: '44 · Cheque prescrito',
  48: '48 · Acima de R$ 100 sem beneficiário',
  49: '49 · Remessa nula',
  other: 'Outra (descreva nas observações)',
} as const

// Locais de estoque.
export const stockLocationKindLabels = {
  box: 'Box',
  cold_room: 'Câmara fria',
  warehouse: 'Depósito',
  other: 'Outro',
} as const

export const vehicleKindLabels = {
  truck: 'Caminhão',
  van: 'Van / furgão',
  pickup: 'Picape',
  car: 'Carro',
  motorcycle: 'Moto',
  other: 'Outro',
} as const

// Situação no mapa (calculada pela API a partir da última posição).
export const vehicleStatusLabels = {
  moving: 'Andando',
  idle: 'Parado, motor ligado',
  stopped: 'Parado',
  offline: 'Sem sinal',
  waiting: 'Aguardando o rastreador',
  no_tracker: 'Sem rastreador',
} as const

export const vehicleStatusColors = {
  moving: 'success',
  idle: 'warning',
  stopped: 'info',
  offline: 'neutral',
  waiting: 'neutral',
  no_tracker: 'neutral',
} as const

// Cor do marcador no mapa (as mesmas cores dos selos acima).
export const vehicleStatusHex = {
  moving: '#16a34a',
  idle: '#d97706',
  stopped: '#2563eb',
  offline: '#6b7280',
  waiting: '#9ca3af',
  no_tracker: '#9ca3af',
} as const

export const licenseCategories = ['B', 'C', 'D', 'E', 'AB', 'AC', 'AD', 'AE'] as const

// --- Vendas ---------------------------------------------------------------------

export const saleStatusLabels = {
  confirmed: 'Confirmada',
  separated: 'Separada',
  delivered: 'Entregue',
  cancelled: 'Cancelada',
} as const

export const saleStatusColors = {
  confirmed: 'primary',
  separated: 'warning',
  delivered: 'success',
  cancelled: 'neutral',
} as const

export const saleChannelLabels = {
  counter: 'Balcão',
  phone: 'Telefone',
  whatsapp: 'WhatsApp',
  email: 'E-mail',
  salesperson: 'Vendedor externo',
  website: 'Site',
} as const

export const saleActionLabels = {
  separate: 'Separar',
  deliver: 'Entregar',
  cancel: 'Cancelar venda',
} as const

export const deliveryModeLabels = {
  pickup: 'Retira no box',
  delivery: 'Entrega',
} as const

export const paymentMethodLabels = {
  cash: 'Dinheiro',
  pix: 'Pix',
  card: 'Cartão',
  boleto: 'Boleto',
  check: 'Cheque',
  credit: 'A prazo (fiado)',
} as const

// Forma de vender (item da venda, preço do dia).
export const unitKindLabels = {
  stock: 'Unidade de estoque',
  kg: 'Quilo',
  packaging: 'Embalagem',
} as const

// De onde veio o preço sugerido na venda.
export const priceSourceLabels = {
  daily: 'Preço do dia',
  table: 'Preço da tabela',
  table_daily: 'Preço do dia com a tabela',
  none: 'Sem preço publicado',
} as const

// --- Contas a receber e caixa ------------------------------------------------------

export const receiptMethodLabels = {
  cash: 'Dinheiro',
  pix: 'Pix',
  card: 'Cartão',
  check: 'Cheque',
  boleto: 'Boleto',
  transfer: 'Transferência',
} as const

export const receivableStateLabels = {
  open: 'Em aberto',
  overdue: 'Vencida',
  paid: 'Quitada',
} as const

export const receivableStateColors = {
  open: 'primary',
  overdue: 'error',
  paid: 'success',
} as const

export const cashMovementLabels = {
  supply: 'Suprimento',
  withdrawal: 'Sangria',
} as const

// --- Estoque por lote ---------------------------------------------------------------

export const lotStateLabels = {
  ok: 'No prazo',
  attention: 'Atenção',
  critical: 'Crítico',
  expired: 'Vencido',
  empty: 'Sem estoque',
} as const

export const lotStateColors = {
  ok: 'success',
  attention: 'warning',
  critical: 'error',
  expired: 'error',
  empty: 'neutral',
} as const

// Cor do dia da entrada: as cores padrão. As que valem ficam em
// Administração → Cores do dia (useDayColors).
export const weekdayLabels = {
  sunday: 'Domingo',
  monday: 'Segunda',
  tuesday: 'Terça',
  wednesday: 'Quarta',
  thursday: 'Quinta',
  friday: 'Sexta',
  saturday: 'Sábado',
} as const

export const weekdayColors: Record<keyof typeof weekdayLabels, { bg: string, text: string, name: string }> = {
  monday: { bg: '#dc2626', text: '#ffffff', name: 'vermelho' },
  tuesday: { bg: '#2563eb', text: '#ffffff', name: 'azul' },
  wednesday: { bg: '#facc15', text: '#1f2937', name: 'amarelo' },
  thursday: { bg: '#16a34a', text: '#ffffff', name: 'verde' },
  friday: { bg: '#f97316', text: '#ffffff', name: 'laranja' },
  saturday: { bg: '#9333ea', text: '#ffffff', name: 'roxo' },
  sunday: { bg: '#6b7280', text: '#ffffff', name: 'cinza' },
}

export const lossReasonLabels = {
  damaged: 'Amassado / caiu',
  overripe: 'Passou do ponto',
  rotten: 'Podre',
  temperature: 'Temperatura da câmara',
  other: 'Outro',
} as const

export const purchaseStatusLabels = {
  open: 'A receber',
  partial: 'Chegou parte',
  received: 'Recebido',
  closed: 'Fechado com pendência',
  cancelled: 'Cancelado',
} as const

export const purchaseStatusColors = {
  open: 'info',
  partial: 'warning',
  received: 'success',
  closed: 'neutral',
  cancelled: 'neutral',
} as const

export const lotEventLabels = {
  hold: 'Posto em avaliação',
  release: 'Liberado para venda',
  priority_on: 'Marcado para sair antes',
  priority_off: 'Voltou à ordem normal',
  photo_added: 'Foto adicionada',
  photo_removed: 'Foto removida',
} as const

export const stockMovementLabels = {
  entry: 'Entrada',
  sale: 'Venda',
  sale_return: 'Volta de venda cancelada',
  loss: 'Perda',
  adjustment: 'Ajuste de contagem',
  select_out: 'Classificação Select (saída)',
  select_in: 'Classificação Select (entrada)',
  transfer_out: 'Transferência (saída)',
  transfer_in: 'Transferência (chegada)',
  transfer_return: 'Transferência cancelada (volta)',
} as const

// --- Fiscal ------------------------------------------------------------------------

export const invoiceModelLabels: Record<number, string> = { 55: 'NF-e', 65: 'NFC-e' }

export const invoiceStatusLabels = {
  draft: 'Rascunho',
  processing: 'Enviando à SEFAZ',
  authorized: 'Autorizada',
  rejected: 'Rejeitada',
  denied: 'Denegada',
  cancelled: 'Cancelada',
  inutilized: 'Número inutilizado',
} as const

export const invoiceStatusColors = {
  draft: 'neutral',
  processing: 'info',
  authorized: 'success',
  rejected: 'error',
  denied: 'error',
  cancelled: 'neutral',
  inutilized: 'neutral',
} as const

export const invoiceEventLabels = {
  cancellation: 'Cancelamento',
  correction: 'Carta de correção',
} as const

export const fiscalEnvironmentLabels = {
  homologation: 'Homologação (teste, sem valor fiscal)',
  production: 'Produção',
} as const

export const fiscalDestinationLabels = {
  internal: 'Dentro do estado',
  interstate: 'Para outro estado',
} as const

export const webOrderStatusLabels = {
  pending: 'Aguardando confirmação',
  accepted: 'Confirmado',
  rejected: 'Não atendido',
  cancelled: 'Cancelado',
} as const

export const webOrderStatusColors = {
  pending: 'warning',
  accepted: 'success',
  rejected: 'error',
  cancelled: 'neutral',
} as const

// Controle de pallets (api/internal/pallet).
export const palletKindLabels = {
  lent: 'Saiu com o cliente',
  returned: 'Voltou do cliente',
  received: 'Veio do fornecedor',
  given_back: 'Devolvido ao fornecedor',
} as const
export const palletKindColors = {
  lent: 'warning',
  returned: 'success',
  received: 'info',
  given_back: 'neutral',
} as const

// Transferência entre boxes.
export const transferStatusLabels = {
  in_transit: 'Em trânsito',
  received: 'Recebida',
  cancelled: 'Cancelada',
} as const
export const transferStatusColors = {
  in_transit: 'warning',
  received: 'success',
  cancelled: 'neutral',
} as const

// Caixa de entrada de pedidos.
export const inboxSourceLabels = {
  email: 'E-mail',
  site: 'Site',
  phone: 'Telefone',
  counter: 'Balcão',
  whatsapp: 'WhatsApp',
  salesperson: 'Vendedor',
  other: 'Outro',
} as const
export const inboxSourceIcons = {
  email: 'i-lucide-mail',
  site: 'i-lucide-globe',
  phone: 'i-lucide-phone',
  counter: 'i-lucide-store',
  whatsapp: 'i-lucide-message-circle',
  salesperson: 'i-lucide-user-round',
  other: 'i-lucide-file-text',
} as const
// O canal da venda que nasce do pedido.
export const inboxSaleChannel = {
  email: 'email',
  site: 'website',
  phone: 'phone',
  counter: 'counter',
  whatsapp: 'whatsapp',
  salesperson: 'salesperson',
  other: 'phone',
} as const
export const inboxStatusLabels = {
  new: 'Novo',
  in_progress: 'Em atendimento',
  converted: 'Virou venda',
  discarded: 'Descartado',
} as const
export const inboxStatusColors = {
  new: 'warning',
  in_progress: 'info',
  converted: 'success',
  discarded: 'neutral',
} as const
export const inboxTimelineLabels = {
  received: 'Pedido recebido',
  claimed: 'Pegou o pedido',
  released: 'Devolveu para a fila',
  customer: 'Cliente definido',
  note: 'Anotação',
  converted: 'Virou venda',
  discarded: 'Descartado',
  reopened: 'Reaberto',
  proposal_sent: 'Proposta de preços enviada',
  proposal_accepted: 'Proposta aceita',
  proposal_lost: 'Proposta perdida',
  sale_confirmed: 'Venda confirmada',
  sale_separated: 'Mercadoria separada',
  sale_delivered: 'Entregue',
  sale_cancelled: 'Venda cancelada',
  invoice_authorized: 'Nota fiscal autorizada',
  invoice_cancelled: 'Nota fiscal cancelada',
} as const
export const inboxTimelineIcons = {
  received: 'i-lucide-inbox',
  claimed: 'i-lucide-hand',
  released: 'i-lucide-undo-2',
  customer: 'i-lucide-user-check',
  note: 'i-lucide-message-square',
  converted: 'i-lucide-shopping-cart',
  discarded: 'i-lucide-archive-x',
  reopened: 'i-lucide-rotate-ccw',
  proposal_sent: 'i-lucide-send',
  proposal_accepted: 'i-lucide-handshake',
  proposal_lost: 'i-lucide-thumbs-down',
  sale_confirmed: 'i-lucide-check',
  sale_separated: 'i-lucide-package-check',
  sale_delivered: 'i-lucide-truck',
  sale_cancelled: 'i-lucide-circle-x',
  invoice_authorized: 'i-lucide-file-check',
  invoice_cancelled: 'i-lucide-file-x',
} as const

// Proposta de preços.
export const proposalStatusLabels = {
  sent: 'Enviada',
  superseded: 'Substituída',
  accepted: 'Aceita',
  lost: 'Perdida',
} as const
export const proposalStatusColors = {
  sent: 'info',
  superseded: 'neutral',
  accepted: 'success',
  lost: 'error',
} as const
export const proposalLostReasonLabels = {
  price: 'Preço',
  delivery: 'Prazo ou entrega',
  no_answer: 'Cliente não respondeu',
  bought_elsewhere: 'Comprou de outro',
  no_stock: 'Faltou mercadoria',
  other: 'Outro motivo',
} as const

// Mapa de pedido por lojas.
export const storeOrderStatusLabels = {
  draft: 'Rascunho',
  confirmed: 'Confirmado',
  cancelled: 'Cancelado',
} as const
export const storeOrderStatusColors = {
  draft: 'warning',
  confirmed: 'success',
  cancelled: 'neutral',
} as const
