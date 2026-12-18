import type { Permission } from '~/types'

// Como o histórico de alterações aparece na tela: nomes dos cadastros, das
// partes de cada cadastro e dos campos em português, e cada valor formatado
// ("Sim", "(21) 99999-0000", "12,5%", "Tomate Italiano"...).
//
// A API manda os nomes das colunas do banco (phone, consignment_commission).
// Coluna nova sem texto aqui aparece com o nome técnico: acrescente abaixo.

export type AuditEntityType = 'party' | 'product' | 'user' | 'role' | 'company' | 'vehicle' | 'driver' | 'certificate' | 'payment_term' | 'stock_location' | 'check' | 'sale' | 'price_table' | 'cash_session' | 'lot' | 'stock_entry' | 'day_color' | 'fiscal_settings' | 'tax_group' | 'invoice' | 'web_order' | 'site_item' | 'card_acquirer' | 'cash_register' | 'unit' | 'stock_transfer' | 'inbox_order' | 'delivery_settings' | 'store_order' | 'purchase_order' | 'portal_signup' | 'proposal'

export const auditEntityLabels: Record<AuditEntityType, string> = {
  party: 'Fornecedor / cliente',
  product: 'Produto',
  user: 'Usuário',
  role: 'Papel',
  company: 'Dados da empresa',
  vehicle: 'Veículo',
  driver: 'Motorista',
  certificate: 'Certificado digital',
  payment_term: 'Condição de pagamento',
  stock_location: 'Local de estoque',
  unit: 'Box',
  stock_transfer: 'Transferência entre boxes',
  inbox_order: 'Pedido recebido',
  delivery_settings: 'Configuração do frete',
  store_order: 'Mapa de pedido por lojas',
  portal_signup: 'Pedido de acesso',
  proposal: 'Proposta de preços',
  check: 'Cheque',
  sale: 'Venda',
  price_table: 'Tabela de preço',
  cash_session: 'Caixa',
  lot: 'Lote',
  stock_entry: 'Entrada de mercadoria',
  purchase_order: 'Pedido de compra',
  day_color: 'Cor do dia',
  fiscal_settings: 'Configuração fiscal',
  tax_group: 'Grupo fiscal',
  invoice: 'Nota fiscal',
  web_order: 'Pedido do site',
  site_item: 'Item do catálogo do site',
  card_acquirer: 'Maquininha de cartão',
  cash_register: 'Balcão',
}

// Endereço da tela de cada cadastro (para o link no histórico geral).
export function auditEntityLink(type: AuditEntityType, id: number): string | undefined {
  switch (type) {
    case 'product': return `/app/products/${id}`
    case 'role': return `/app/settings/roles/${id}`
    case 'company': return '/app/settings/company'
    case 'user': return '/app/settings/users'
    case 'vehicle': return '/app/fleet/vehicles'
    case 'driver': return '/app/fleet/drivers'
    case 'certificate': return '/app/settings/certificate'
    case 'payment_term': return '/app/settings/payment-terms'
    case 'stock_location': return '/app/settings/stock-locations'
    case 'unit': return '/app/settings/stock-locations'
    case 'stock_transfer': return `/app/stock/transfers?t=${id}`
    case 'inbox_order': return `/app/sales/inbox?pedido=${id}`
    case 'check': return `/app/finance/checks?cheque=${id}`
    case 'sale': return `/app/sales?venda=${id}`
    case 'price_table': return `/app/sales/price-tables?tabela=${id}`
    case 'cash_session': return `/app/finance/cash?caixa=${id}`
    case 'lot': return `/app/stock?lote=${id}`
    case 'stock_entry': return `/app/stock/entries/${id}`
    case 'purchase_order': return `/app/purchases/${id}`
    case 'day_color': return '/app/settings/day-colors'
    case 'fiscal_settings': return '/app/settings/fiscal'
    case 'delivery_settings': return '/app/settings/delivery'
    case 'store_order': return `/app/sales/maps/${id}`
    case 'portal_signup': return '/app/access-requests'
    case 'proposal': return '/app/sales/inbox'
    case 'tax_group': return `/app/settings/fiscal?grupo=${id}`
    case 'invoice': return `/app/fiscal/invoices?nota=${id}`
    case 'web_order': return `/app/sales/web-orders?pedido=${id}`
    case 'site_item': return '/app/settings/site'
    case 'card_acquirer': return '/app/settings/card-fees'
    case 'cash_register': return '/app/finance/cash'
    default: return undefined // pessoa: pode ser fornecedor e/ou cliente
  }
}

// Parte do cadastro que mudou (tabela do banco).
export const auditTableLabels: Record<string, string> = {
  parties: 'Cadastro',
  party_contacts: 'Contato',
  suppliers: 'Dados de fornecedor',
  customers: 'Dados de cliente',
  supplier_products: 'Produto do fornecedor',
  products: 'Produto',
  product_packagings: 'Embalagem',
  users: 'Usuário',
  roles: 'Papel',
  role_permissions: 'Permissão',
  company: 'Empresa',
  drivers: 'Motorista',
  vehicles: 'Veículo',
  digital_certificates: 'Certificado digital',
  bank_accounts: 'Conta bancária',
  payment_terms: 'Condição de pagamento',
  stock_locations: 'Local de estoque',
  units: 'Box',
  stock_transfers: 'Transferência entre boxes',
  stock_transfer_items: 'Item da transferência',
  inbox_orders: 'Pedido recebido',
  delivery_settings: 'Configuração do frete',
  customer_distances: 'Distância até o cliente',
  customer_stores: 'Loja do cliente',
  customer_products: 'Código de produto do cliente',
  store_orders: 'Mapa de pedido por lojas',
  store_order_lines: 'Linha do mapa',
  portal_signups: 'Pedido de acesso',
  proposals: 'Proposta de preços',
  checks: 'Cheque',
  check_movements: 'Movimentação do cheque',
  sales: 'Venda',
  sale_items: 'Item da venda',
  sale_installments: 'Parcela',
  daily_prices: 'Preço do dia',
  price_tables: 'Tabela de preço',
  price_table_items: 'Preço próprio da tabela',
  receipts: 'Recebimento',
  cash_sessions: 'Caixa',
  cash_movements: 'Sangria / suprimento',
  lots: 'Lote',
  stock_entries: 'Entrada de mercadoria',
  stock_movements: 'Movimentação do estoque',
  select_classifications: 'Classificação Faisão Select',
  day_colors: 'Cor do dia',
  fiscal_settings: 'Configuração fiscal',
  tax_groups: 'Grupo fiscal',
  tax_rules: 'Regra de imposto',
  invoices: 'Nota fiscal',
  invoice_sequences: 'Numeração das notas',
  portal_accounts: 'Acesso à área do cliente',
  web_orders: 'Pedido do site',
  web_order_items: 'Item do pedido do site',
  site_items: 'Item do catálogo do site',
  card_acquirers: 'Maquininha de cartão',
  card_fee_rates: 'Taxa da maquininha',
  cash_registers: 'Balcão',
  pallet_movements: 'Pallets',
}

export const auditActionLabels = { created: 'incluído', updated: 'alterado', deleted: 'removido' } as const

const fieldLabels: Record<string, string> = {
  // maquininhas de cartão
  anticipate_installments: 'Antecipa o parcelado',
  bank_account_id: 'Conta onde cai',
  modality: 'Modalidade',
  installments: 'Parcelas',
  fee_percent: 'Taxa',
  settlement_days: 'Prazo (dias)',
  acquirer_id: 'Maquininha',
  // Faisão Select
  select_eligible: 'Elegível à Faisão Select',
  select_criteria: 'Critérios da Faisão Select',
  parent_lot_id: 'Lote de origem',
  related_lot_id: 'Outro lote',
  select_lot_id: 'Lote Select',
  criteria: 'Critérios conferidos',
  direction: 'Operação',
  // catálogo do site
  select_option: 'Opção Faisão Select',
  line: 'Linha de produto',
  position: 'Posição na lista',
  // pessoa
  person_type: 'Tipo de pessoa',
  document: 'CPF/CNPJ',
  legal_name: 'Razão social / nome',
  trade_name: 'Nome fantasia / apelido',
  state_registration: 'Inscrição estadual',
  taxpayer_type: 'Contribuinte do ICMS',
  email: 'E-mail',
  phone: 'Telefone',
  whatsapp: 'WhatsApp',
  postal_code: 'CEP',
  street: 'Logradouro',
  number: 'Número',
  complement: 'Complemento',
  district: 'Bairro',
  city_id: 'Município',
  pix_key_type: 'Tipo de chave PIX',
  pix_key: 'Chave PIX',
  bank: 'Banco',
  bank_branch: 'Agência',
  bank_account: 'Conta',
  bank_account_type: 'Tipo de conta',
  bank_account_holder: 'Titular da conta',
  bank_account_holder_document: 'CPF/CNPJ do titular',
  notes: 'Observações',
  // contato
  name: 'Nome',
  role: 'Função',
  is_whatsapp: 'É WhatsApp',
  // fornecedor / cliente
  supplier_type: 'Tipo de fornecedor',
  customer_type: 'Tipo de cliente',
  default_purchase_mode: 'Modalidade padrão',
  consignment_commission: 'Comissão da consignação',
  payment_term_days: 'Prazo de pagamento (dias)',
  ceasa_pavilion: 'Pavilhão na CEASA',
  ceasa_box: 'Box',
  status: 'Situação',
  blocked_reason: 'Motivo do bloqueio',
  // fornecedor × produto
  product_id: 'Produto',
  supplier_product_name: 'Nome na nota do fornecedor',
  months: 'Safra',
  purchase_mode: 'Modalidade',
  preferred: 'Preferencial',
  // produto
  code: 'Código',
  variety: 'Variedade',
  grade: 'Classificação',
  category: 'Categoria',
  stock_unit: 'Unidade de estoque',
  nominal_weight_kg: 'Peso médio (kg)',
  sells_by_weight: 'Vende por peso',
  ncm: 'NCM',
  origin: 'Origem',
  active: 'Ativo',
  quantity: 'Quantidade',
  // usuários e papéis
  role_id: 'Papel',
  description: 'Descrição',
  permission: 'Permissão',
  key: 'Chave do sistema',
  // empresa
  tax_regime: 'Regime tributário',
  // frota
  license_number: 'Número da CNH',
  license_category: 'Categoria da CNH',
  license_expires_on: 'Validade da CNH',
  plate: 'Placa',
  kind: 'Tipo',
  capacity_kg: 'Capacidade (kg)',
  driver_id: 'Motorista habitual',
  tracker_imei: 'IMEI do rastreador',
  // certificado digital
  holder_name: 'Titular',
  issuer: 'Autoridade certificadora',
  serial_number: 'Número de série',
  fingerprint: 'Impressão digital (SHA-256)',
  not_before: 'Válido a partir de',
  not_after: 'Vencimento',
  uploaded_by: 'Enviado por',
  replaced_at: 'Substituído em',
  // conta bancária
  ispb: 'Banco',
  legacy_bank: 'Banco (digitado antes da lista)',
  branch: 'Agência',
  branch_digit: 'Dígito da agência',
  number_digit: 'Dígito da conta',
  account_type: 'Tipo de conta',
  holder_document: 'CPF/CNPJ do titular',
  label: 'Apelido',
  is_default: 'Conta principal',
  issues_boleto: 'Emite boleto',
  boleto_wallet: 'Carteira',
  boleto_agreement: 'Convênio',
  // condição de pagamento
  days: 'Prazos (dias)',
  default_payment_term_id: 'Condição de pagamento padrão',
  // local de estoque
  min_temp: 'Temperatura mínima',
  max_temp: 'Temperatura máxima',
  // cheque
  amount: 'Valor',
  issue_date: 'Emissão',
  good_for: 'Bom para',
  issuer_name: 'Emitente',
  issuer_document: 'CPF/CNPJ do emitente',
  returns_count: 'Devoluções',
  occurred_on: 'Data',
  return_reason: 'Alínea',
  company_account_id: 'Conta da empresa',
  check_id: 'Cheque',
  // venda
  customer_id: 'Cliente',
  channel: 'Canal',
  salesperson_id: 'Vendedor',
  delivery_mode: 'Entrega',
  delivery_date: 'Data de entrega',
  payment_term_id: 'Condição de pagamento',
  subtotal: 'Subtotal',
  discount: 'Desconto',
  total: 'Total',
  cancel_reason: 'Motivo do cancelamento',
  unit_kind: 'Vendido por',
  packaging_id: 'Embalagem',
  unit_label: 'Unidade',
  stock_quantity: 'Quantidade em estoque',
  unit_price: 'Preço unitário',
  gross: 'Valor bruto',
  due_date: 'Vencimento',
  method: 'Forma de pagamento',
  delivered_at: 'Entregue em',
  cancelled_at: 'Cancelada em',
  sold_at: 'Vendida em',
  list_price: 'Preço de tabela',
  // preços
  price_date: 'Dia',
  price: 'Preço',
  adjustment_percent: 'Ajuste sobre o preço do dia (%)',
  price_table_id: 'Tabela de preço',
  // contas a receber e caixa
  paid_amount: 'Valor pago',
  paid_at: 'Quitada em',
  installment_id: 'Parcela',
  received_on: 'Recebido em',
  reversed_at: 'Estornado em',
  reversed_by: 'Estornado por',
  reverse_reason: 'Motivo do estorno',
  cash_session_id: 'Caixa',
  register_id: 'Balcão',
  unit_id: 'Box',
  late_fee: 'Multa',
  interest: 'Juros',
  late_fee_percent: 'Multa de atraso (%)',
  daily_interest: 'Juros de atraso por dia',
  opening_amount: 'Troco (abertura)',
  opened_at: 'Aberto em',
  closed_at: 'Fechado em',
  expected_amount: 'Esperado em dinheiro',
  counted_amount: 'Contado',
  reason: 'Motivo',
  credit_limit: 'Limite de crédito',
  credit_override_by: 'Crédito liberado por',
  user_id: 'Usuário',
  created_by: 'Criado por',
  // estoque
  color: 'Cor',
  weekday: 'Dia da semana',
  shelf_life_days: 'Validade (dias)',
  expires_on: 'Vence em',
  balance: 'Saldo',
  weight_kg: 'Peso (kg)',
  unit_cost: 'Custo por unidade',
  location_id: 'Local',
  entry_id: 'Entrada',
  document_number: 'Nota / romaneio',
  hold_reason: 'Em avaliação (motivo)',
  expected_on: 'Entrega prevista',
  closed_reason: 'Motivo do fechamento',
  cancelled: 'Cancelado',
  purchase_order_id: 'Pedido de compra',
  purchase_order_line_id: 'Linha do pedido de compra',
  held_at: 'Em avaliação desde',
  held_by: 'Pôs em avaliação',
  priority_reason: 'Sai antes (motivo)',
  priority_at: 'Sai antes desde',
  shortage_ack_at: 'Aguardando reposição desde',
  shortage_ack_by: 'Decidiu aguardar reposição',
  shortage_ack_note: 'Aguardar reposição (observação)',
  // fiscal
  environment: 'Ambiente',
  nfe_series: 'Série da NF-e',
  nfce_series: 'Série da NFC-e',
  nfce_csc_id: 'Id do CSC',
  operation_nature: 'Natureza da operação',
  next_number: 'Próximo número',
  desired_date: 'Data desejada',
  quoted_price: 'Preço que o cliente viu',
  reject_reason: 'Motivo da recusa',
  decided_at: 'Decidido em',
  decided_by: 'Decidido por',
  tech_cnpj: 'CNPJ do responsável técnico',
  tech_contact: 'Contato do responsável técnico',
  tech_email: 'E-mail do responsável técnico',
  tech_phone: 'Telefone do responsável técnico',
  nfce_qrcode_url: 'Endereço do QR Code da NFC-e',
  nfce_consult_url: 'Endereço de consulta da NFC-e',
  additional_info: 'Informações complementares',
  validated_by: 'Validado por',
  validated_at: 'Validado em',
  destination: 'Destino',
  cfop: 'CFOP',
  icms_cst: 'CST/CSOSN do ICMS',
  icms_rate: 'Alíquota de ICMS',
  pis_cst: 'CST do PIS',
  pis_rate: 'Alíquota de PIS',
  cofins_cst: 'CST da COFINS',
  cofins_rate: 'Alíquota de COFINS',
  ibs_cbs_cst: 'CST do IBS/CBS',
  ibs_cbs_class: 'Classificação tributária (cClassTrib)',
  tax_group_id: 'Grupo fiscal',
  cest: 'CEST',
  model: 'Modelo',
  series: 'Série',
  access_key: 'Chave de acesso',
  protocol: 'Protocolo',
}

// Campos da própria ligação que não interessam na tela.
const hiddenFields = new Set(['sale_id', 'session_id@cash_movements', 'price_table_id@price_table_items', 'product_id@daily_prices', 'updated_by@daily_prices', 'supplier_id', 'party_id', 'company_id', 'role_id@role_permissions', 'product_id@product_packagings'])

export function auditFieldVisible(table: string, field: string) {
  return !hiddenFields.has(field) && !hiddenFields.has(`${field}@${table}`)
}

export function auditFieldLabel(table: string, field: string) {
  if (table === 'vehicles' && field === 'description') return 'Descrição'
  if (table === 'roles' && field === 'name') return 'Nome do papel'
  if (table === 'bank_accounts' && field === 'number') return 'Conta'
  if (table === 'stock_locations' && field === 'is_default') return 'Local padrão'
  if (table === 'checks' && field === 'number') return 'Número do cheque'
  if (table === 'sales' && field === 'number') return 'Número da venda'
  if (table === 'sales' && field === 'discount') return 'Desconto'
  if (table === 'sale_installments' && field === 'number') return 'Parcela'
  if (table === 'sale_installments' && field === 'amount') return 'Valor'
  if (table === 'checks' && field === 'account') return 'Conta'
  if (table === 'checks' && field === 'party_id') return 'Cliente / fornecedor'
  if (table === 'check_movements' && field === 'kind') return 'Movimentação'
  if (table === 'check_movements' && field === 'party_id') return 'Fornecedor'
  if (table === 'stock_locations' && field === 'kind') return 'Tipo de local'
  if (table === 'site_items' && field === 'category') return 'Categoria no site'
  if (table === 'lots' && field === 'line') return 'Linha'
  if (table === 'site_items' && field === 'name') return 'Nome no site'
  return fieldLabels[field] ?? field
}

// Campos que apontam para outro cadastro: o nome vem em refs ("product:12").
const refKinds: Record<string, string> = {
  product_id: 'product', role_id: 'role', driver_id: 'driver', city_id: 'city', uploaded_by: 'user',
  default_payment_term_id: 'payment_term',
  payment_term_id: 'payment_term',
  customer_id: 'party',
  salesperson_id: 'user',
  price_table_id: 'price_table',
  reversed_by: 'user',
  user_id: 'user',
  created_by: 'user',
  credit_override_by: 'user',
  check_id: 'check',
  location_id: 'stock_location',
  unit_id: 'unit',
  parent_lot_id: 'lot',
  related_lot_id: 'lot',
  select_lot_id: 'lot',
  acquirer_id: 'card_acquirer',
  register_id: 'cash_register',
  entry_id: 'stock_entry',
  purchase_order_id: 'purchase_order',
  tax_group_id: 'tax_group',
}

const enumLabels: Record<string, Record<string, string>> = {
  person_type: personTypeLabels,
  taxpayer_type: taxpayerTypeLabels,
  pix_key_type: pixKeyTypeLabels,
  bank_account_type: bankAccountTypeLabels,
  supplier_type: supplierTypeLabels,
  customer_type: customerTypeLabels,
  default_purchase_mode: purchaseModeLabels,
  purchase_mode: purchaseModeLabels,
  // situação do fornecedor/cliente e do cheque (valores diferentes)
  status: { ...supplierStatusLabels, ...checkStatusLabels, ...saleStatusLabels },
  channel: saleChannelLabels,
  delivery_mode: deliveryModeLabels,
  unit_kind: unitKindLabels,
  method: { ...paymentMethodLabels, ...receiptMethodLabels },
  return_reason: checkReturnReasonLabels,
  // produto e catálogo do site ("fruit" e "egg" nos dois)
  category: { ...siteCategoryLabels, ...productCategoryLabels, exotic: siteCategoryLabels.exotic },
  // "line": linha do item do site (faisaozinho/select) e do lote (conventional/select)
  line: { ...siteLineLabels, conventional: 'Convencional', select: 'Faisão Select' },
  direction: { classify: 'Classificou', declassify: 'Desclassificou' },
  modality: { debit: 'Débito', credit: 'Crédito', pix: 'Pix' },
  stock_unit: stockUnitLabels,
  tax_regime: taxRegimeLabels,
  // "kind" existe no veículo e no local de estoque; os valores não se repetem
  // (fora "other", que é "Outro" nos dois).
  kind: { ...vehicleKindLabels, ...stockLocationKindLabels, ...checkMovementLabels, ...stockMovementLabels, ...palletKindLabels },
  reason: lossReasonLabels,
  account_type: bankAccountTypeLabels,
}

// Texto de cada permissão ("Fornecedores: Ver").
function permissionText(code: string) {
  for (const r of permissionResources) {
    const a = r.actions.find(x => x.permission === code)
    if (a) return r.actions.length > 1 ? `${r.label}: ${a.label}` : r.label
  }
  return code
}

// Formata um valor do histórico para a tela. undefined = campo vazio.
export function auditValue(field: string, value: unknown, refs: Record<string, string>): string {
  if (value === undefined || value === null || value === '') return 'vazio'
  if (typeof value === 'boolean') return value ? 'Sim' : 'Não'
  const s = String(value)
  if (refKinds[field]) return refs[`${refKinds[field]}:${s}`] ?? `#${s}`
  // Banco: a API manda o nome em refs pela chave numérica do ISPB ("bank:60701190").
  if (field === 'ispb') return refs[`bank:${Number(s)}`] ?? `ISPB ${s}`
  if (enumLabels[field]?.[s]) return enumLabels[field][s]!
  switch (field) {
    case 'document':
    case 'bank_account_holder_document':
    case 'holder_document':
      return formatDocument(s)
    case 'phone':
    case 'whatsapp':
      return formatPhone(s)
    case 'postal_code':
      return formatPostalCode(s)
    case 'ncm':
      return formatNcm(s)
    case 'plate':
      return formatPlate(s)
    case 'origin':
      return productOriginLabels[Number(s)] ?? s
    case 'consignment_commission':
      return formatPercent(s)
    case 'months':
      return Array.isArray(value) && value.length ? formatMonths(value as number[]) : 'o ano todo'
    case 'permission':
      return permissionText(s)
    case 'license_expires_on':
      return new Date(`${s}T12:00:00`).toLocaleDateString('pt-BR')
    case 'amount':
      return Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
    case 'issue_date':
    case 'good_for':
    case 'occurred_on':
      return new Date(`${s}T12:00:00`).toLocaleDateString('pt-BR')
    case 'issuer_document':
      return formatDocument(s)
    case 'min_temp':
    case 'max_temp':
      return `${s.replace('.', ',')}\u00a0°C`
    case 'days':
      return Array.isArray(value) ? `${(value as number[]).join('/')} (${termDescription(value as number[])})` : s
    case 'not_before':
    case 'not_after':
    case 'replaced_at':
      return new Date(s).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' })
  }
  if (typeof value === 'number') return value.toLocaleString('pt-BR')
  if (Array.isArray(value)) return value.join(', ')
  return s
}

// Nome curto da linha que entrou ou saiu ("Contato Seu Jorge", "Permissão Fornecedores: Ver").
export function auditRowTitle(table: string, fields: { name: string, old?: unknown, new?: unknown }[], refs: Record<string, string>) {
  const get = (n: string) => {
    const f = fields.find(x => x.name === n)
    return f ? (f.new ?? f.old) : undefined
  }
  const label = auditTableLabels[table] ?? table
  if (table === 'role_permissions') return `${label}: ${permissionText(String(get('permission')))}`
  if (table === 'supplier_products') return `${label}: ${auditValue('product_id', get('product_id'), refs)}`
  if (table === 'bank_accounts') {
    const bank = get('ispb') ? auditValue('ispb', get('ispb'), refs) : String(get('legacy_bank') ?? '')
    return `${label}: ${bank}, ag. ${String(get('branch') ?? '')}, conta ${String(get('number') ?? '')}`
  }
  const name = get('name') ?? get('plate') ?? get('legal_name') ?? get('holder_name')
  return name ? `${label}: ${String(name)}` : label
}

// Quem pode ver o histórico de cada tipo de cadastro (igual à API).
export function canSeeHistory(can: (p: Permission) => boolean, type: AuditEntityType) {
  if (can('audit.view')) return true
  switch (type) {
    case 'party': return can('suppliers.view') || can('customers.view')
    case 'product': return can('products.view')
    case 'user':
    case 'role': return can('users.manage')
    case 'company': return can('company.edit')
    default: return can('fleet.view')
  }
}
