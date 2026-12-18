<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'
import type { CustomerCredit, InboxOrder, PriceQuote, SaleDetail } from '~/types'
import type { components } from '~/types/api'
import type { ProductUnits } from '~/composables/useProductUnits'

// Nova venda / pedido, ou alteração de um pedido ainda confirmado.
//   <SalesSaleForm :sale="null" />   (nova)
//   <SalesSaleForm :sale="venda" />  (alterar)
// Os totais aqui são só para conferência: quem calcula de verdade é a API.
// webOrder: confirmar um pedido do site (a venda nasce preenchida com ele).
// inboxOrder: lançar a venda de um pedido da caixa de entrada (fica ligada a ele).
const props = defineProps<{ sale: SaleDetail | null, webOrder?: components['schemas']['WebOrder'] | null, inboxOrder?: InboxOrder | null }>()

const api = useApi()
const toast = useToast()

type Channel = keyof typeof saleChannelLabels
type Method = keyof typeof paymentMethodLabels
interface Row {
  key: number
  product: PickedProduct | null
  info: ProductUnits | null
  unit: string // 'stock' | 'kg' | 'pk:<id>'
  line: 'conventional' | 'select' // Faisão Select: preço próprio, sai só de lote Select
  quantity: number | null
  unitPrice: number | null
  discount: number | null
  quotes: PriceQuote[] // preços sugeridos do produto para o cliente
  priceTouched: boolean // a pessoa digitou o preço: não troca mais sozinho
  available: number | null // estoque disponível do produto (saldo − pedidos)
}

const today = () => new Date().toLocaleDateString('sv-SE')
let nextKey = 1
const emptyRow = (): Row => ({ key: nextKey++, product: null, info: null, unit: 'stock', line: 'conventional', quantity: 1, unitPrice: null, discount: null, quotes: [], priceTouched: false, available: null })

const s = props.sale
// Box que vende: o estoque sai só dos lotes dele (padrão: o box atual).
const boxes = useUnits()
const form = reactive({
  unitId: (s?.unitId ?? boxes.current.value ?? undefined) as number | undefined,
  channel: (s?.channel ?? 'counter') as Channel,
  customerId: s?.customer?.id ?? null as number | null,
  deliveryMode: (s?.deliveryMode ?? 'pickup') as 'pickup' | 'delivery',
  deliveryDate: s?.deliveryDate ?? today(),
  paymentTermId: s?.paymentTerm?.id ?? null as number | null,
  paymentMethod: (s?.installments[0]?.method ?? 'auto') as Method | 'auto',
  deliverNow: !s,
  notes: s?.notes ?? '',
})
const rows = ref<Row[]>([emptyRow()])

// --- Pedido do site: cliente, entrega, observação e itens já vêm do pedido ----------------
const wo = props.webOrder
if (wo) {
  Object.assign(form, {
    channel: 'website', customerId: wo.customerId, deliveryMode: wo.deliveryMode, deliveryDate: wo.desiredDate,
    notes: [wo.store ? `Loja ${wo.store.name} (${wo.store.code})` : '', wo.notes ?? ''].filter(Boolean).join(' · '), deliverNow: false,
  })
  rows.value = (wo.items ?? []).map(it => ({
    ...emptyRow(),
    product: { id: it.productId, displayName: it.productName },
    unit: it.unitKind === 'packaging' ? `pk:${it.packagingId}` : it.unitKind,
    line: it.line, // o cliente pediu Faisão Select: o preço e o estoque vêm do Select
    quantity: Number(it.quantity),
    // O preço que o cliente viu vale; "a confirmar" fica com o sugerido de hoje.
    unitPrice: it.quotedPrice != null ? Number(it.quotedPrice) : null,
    priceTouched: it.quotedPrice != null,
  }))
  onMounted(async () => {
    for (const r of rows.value) {
      r.info = await productInfo(r.product!.id)
      await Promise.all([loadQuotes(r), loadAvailability(r)])
    }
  })
}
// --- Pedido da caixa de entrada: canal e cliente vêm dele; os itens, quem lê lança ------------
const io = props.inboxOrder
const proposalUsed = ref<string | null>(null)
if (io) {
  Object.assign(form, {
    channel: inboxSaleChannel[io.source] as Channel, customerId: io.customer?.id ?? null,
    deliveryMode: io.source === 'counter' ? 'pickup' : form.deliveryMode, deliverNow: io.source === 'counter',
  })
}
// Proposta aceita (ou a última enviada): a venda nasce com os itens e preços dela.
if (io) {
  const { data: pr } = await api.GET('/inbox/{id}/proposals', { params: { path: { id: io.id } } })
  const prop = (pr?.items ?? []).find(p => p.status === 'accepted') ?? (pr?.items ?? []).find(p => p.status === 'sent')
  if (prop) {
    Object.assign(form, {
      deliveryMode: prop.deliveryMode,
      paymentTermId: prop.paymentTermId ?? form.paymentTermId,
      notes: [`Proposta ${prop.inboxOrderId}.${prop.version}`, prop.notes ?? ''].filter(Boolean).join(' · '),
      deliverNow: false,
    })
    rows.value = prop.items.map(it => ({
      ...emptyRow(),
      product: { id: it.productId, displayName: it.productName },
      unit: it.unitKind === 'packaging' ? `pk:${it.packagingId}` : it.unitKind,
      line: it.line,
      quantity: Number(it.quantity),
      unitPrice: Number(it.unitPrice), // o preço combinado na proposta vale
      priceTouched: true,
    }))
    proposalUsed.value = `${prop.inboxOrderId}.${prop.version}`
    onMounted(async () => {
      for (const r of rows.value) {
        r.info = await productInfo(r.product!.id)
        await Promise.all([loadQuotes(r), loadAvailability(r)])
      }
    })
  }
}
const inboxWho = io ? (io.customer?.name || io.senderName || io.senderEmail || 'cliente não identificado') : ''
const showOriginal = ref(true)

const unpricedFromOrder = (row: Row) => !!wo && !row.priceTouched && (wo.items ?? []).some(it => it.productId === row.product?.id && it.line === row.line && it.quotedPrice == null)
const saving = ref(false)
const error = ref('')

// --- Produtos de cada linha --------------------------------------------------------------
const units = useProductUnits()
const productInfo = units.load
async function pickProduct(row: Row, p: PickedProduct | null) {
  row.product = p
  row.info = p ? await productInfo(p.id) : null
  row.unit = 'stock'
  row.line = 'conventional'
  row.priceTouched = false
  await Promise.all([loadQuotes(row), loadAvailability(row)])
}
// Faisão Select: outro preço do dia e outro estoque (só os lotes Select).
async function changeLine(row: Row, select: boolean) {
  row.line = select ? 'select' : 'conventional'
  row.priceTouched = false
  await Promise.all([loadQuotes(row), loadAvailability(row)])
}

// --- Estoque: vende sem estoque, mas avisa ---------------------------------------------
watch(boxes.current, (v) => { if (!form.unitId) form.unitId = v ?? undefined })
watch(() => form.unitId, () => { for (const r of rows.value) loadAvailability(r) })
async function loadAvailability(row: Row) {
  row.available = null
  if (!row.product) return
  const { data } = await api.GET('/stock/products/{id}/availability', {
    params: { path: { id: row.product.id }, query: { excludeSaleId: props.sale?.id, line: row.line, unitId: form.unitId ?? undefined } },
  })
  row.available = data ? Number(data.available) : null
}
// A quantidade da linha em unidades de estoque (igual à conta da API).
function stockQty(row: Row): number | null {
  const i = row.info
  if (!i || !row.quantity) return null
  if (row.unit === 'stock') return row.quantity
  if (row.unit === 'kg') return i.stockUnit === 'kg' ? row.quantity : i.nominalWeightKg ? row.quantity / Number(i.nominalWeightKg) : null
  const p = i.packagings.find(x => `pk:${x.id}` === row.unit)
  return p?.quantity ? row.quantity * Number(p.quantity) : null
}
function stockHint(row: Row) {
  if (row.available == null || !row.info) return ''
  const u = stockUnitShort[row.info.stockUnit]
  return `${row.line === 'select' ? 'estoque Select' : 'estoque'}: ${row.available.toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${u} disponíveis`
}
const overStock = (row: Row) => {
  const q = stockQty(row)
  return q != null && row.available != null && q > row.available + 1e-9
}
const unitItems = (row: Row) => units.options(row.info)

// --- Preço sugerido: preço do dia, com a tabela do cliente ----------------------------
const priceTable = ref<string | null>(null)
const credit = ref<CustomerCredit | null>(null) // limite e o que o cliente deve
async function loadQuotes(row: Row) {
  if (!row.product) return void (row.quotes = [])
  const { data } = await api.GET('/prices/quote', {
    params: { query: { productId: row.product.id, customerId: form.customerId ?? undefined, date: props.sale?.soldAt.slice(0, 10), line: row.line } },
  })
  row.quotes = data?.items ?? []
  priceTable.value = data?.priceTable ?? null
  applyQuote(row)
}
function quoteOf(row: Row) {
  const { unitKind, packagingId } = splitUnit(row.unit)
  return row.quotes.find(q => q.unitKind === unitKind && (q.packagingId ?? undefined) === packagingId)
}
const listPrice = (row: Row) => {
  const p = quoteOf(row)?.price
  return p != null ? Number(p) : null
}
// Preço ainda não digitado: usa o sugerido.
function applyQuote(row: Row) {
  if (row.priceTouched) return
  row.unitPrice = listPrice(row)
}
function changeUnit(row: Row, unit: string) {
  row.unit = unit
  applyQuote(row)
}
function typePrice(row: Row, v: number | null) {
  // O campo também avisa quando o valor muda por fora (preço sugerido): só
  // conta como digitado se mudou de verdade.
  if (v === row.unitPrice) return
  row.unitPrice = v
  row.priceTouched = true
}
// "Tabela R$ 99,00 (preço do dia R$ 110,00 de 29/11)"
function priceHint(row: Row) {
  const q = quoteOf(row)
  if (!q || q.price == null) return row.product ? (row.line === 'select' ? 'Sem preço Select publicado' : 'Sem preço publicado') : ''
  let s = `${row.line === 'select' ? `${priceSourceLabels[q.source]} Select` : priceSourceLabels[q.source]}: ${brl(cents(Number(q.price)))}`
  if (q.source !== 'daily' && q.dailyPrice != null) s += ` (dia ${brl(cents(Number(q.dailyPrice)))})`
  if (q.dailyDate && q.dailyDate !== (props.sale?.soldAt.slice(0, 10) ?? today())) {
    s += ` · último publicado em ${new Date(`${q.dailyDate}T12:00:00`).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' })}`
  }
  return s
}
const belowList = (row: Row) => {
  const l = listPrice(row)
  return l != null && row.unitPrice != null && cents(row.unitPrice) < cents(l)
}
// "1 cx ≈ 20 kg": ajuda a conferir a venda a quilo.
function unitHint(row: Row) {
  const i = row.info
  if (!i || !row.quantity) return ''
  if (row.unit === 'kg' && i.nominalWeightKg) {
    const boxes = row.quantity / Number(i.nominalWeightKg)
    return `≈ ${boxes.toLocaleString('pt-BR', { maximumFractionDigits: 2 })} ${stockUnitShort[i.stockUnit]} (peso médio ${Number(i.nominalWeightKg).toLocaleString('pt-BR')} kg)`
  }
  if (row.unit.startsWith('pk:')) {
    const p = i.packagings.find(x => `pk:${x.id}` === row.unit)
    if (p?.quantity) return `= ${(row.quantity * Number(p.quantity)).toLocaleString('pt-BR')} ${stockUnitShort[i.stockUnit]}`
    if (p) return 'Quantidade da embalagem varia'
  }
  return ''
}

// Ao alterar: monta as linhas a partir dos itens gravados.
if (s) {
  rows.value = await Promise.all(s.items.map(async it => ({
    key: nextKey++,
    product: { id: it.productId, displayName: it.productName },
    info: await productInfo(it.productId),
    unit: joinUnit(it.unitKind, it.packagingId),
    line: it.line,
    quantity: Number(it.quantity),
    unitPrice: Number(it.unitPrice),
    discount: Number(it.discount) || null,
    quotes: [],
    priceTouched: true, // o preço gravado fica; o sugerido só aparece como dica
    available: null,
  })))
  for (const r of rows.value) {
    loadQuotes(r)
    loadAvailability(r)
  }
}

// --- Totais -----------------------------------------------------------------------------
const cents = (n: number | null) => Math.round((n ?? 0) * 100)
const rowGross = (r: Row) => Math.round((r.quantity ?? 0) * cents(r.unitPrice))
const rowTotal = (r: Row) => rowGross(r) - cents(r.discount)
const subtotal = computed(() => rows.value.reduce((a, r) => a + rowGross(r), 0))
const discount = computed(() => rows.value.reduce((a, r) => a + cents(r.discount), 0))
// Mercadorias (itens − desconto); o total soma o frete da entrega.
const goods = computed(() => subtotal.value - discount.value)

// --- Frete por km (entrega pelo Faisão) ----------------------------------------------------
// A distância vem do cadastro do cliente (calculada uma vez e guardada); quem
// vende pode ajustar o km desta venda e o valor (para menos conta como desconto).
type DeliverySettings = components['schemas']['Settings']
type FreightQuote = components['schemas']['Quote']
const deliverySettings = ref<DeliverySettings | null>(null)
api.GET('/delivery/settings').then(({ data }) => { deliverySettings.value = (data ?? null) as DeliverySettings | null })
const sf = s?.freight
const freight = reactive({
  km: sf?.km != null ? Number(sf.km) : null as number | null,
  amount: sf ? Number(sf.amount) : null as number | null,
  kmTouched: !!sf?.km,
  amountTouched: !!sf && sf.suggested != null && sf.amount !== sf.suggested,
  quote: null as FreightQuote | null,
  // De que box sai o caminhão (vazio = o box da venda).
  fromUnit: (sf?.fromUnitId ?? null) as number | null,
  loading: false,
  saving: false,
})
const freightOn = computed(() => form.deliveryMode === 'delivery' && (!!deliverySettings.value?.enabled || !!sf))
const freightUnit = computed(() => freight.fromUnit ?? form.unitId ?? boxes.current.value ?? deliverySettings.value?.units[0]?.id ?? null)
// Mais de um box: escolhe de qual sai a entrega.
const originItems = computed(() => (deliverySettings.value?.units ?? []).map(u => ({
  value: u.id, label: u.latitude != null ? u.name : `${u.name} (sem local)`,
})))
// A regra (a mesma da API): km × preço (× 2 com ida e volta), mínimo, grátis acima.
const suggestedFreight = computed<number | null>(() => {
  const st = deliverySettings.value
  if (freight.km == null || !st?.pricePerKm) return null
  if (st.freeAbove && goods.value >= cents(Number(st.freeAbove))) return 0
  const km = st.roundTrip ? freight.km * 2 : freight.km
  const fee = Math.round(cents(Number(st.pricePerKm)) * km)
  return Math.max(fee, cents(Number(st.minimumFee)))
})
const freightFree = computed(() => !!deliverySettings.value?.freeAbove && goods.value >= cents(Number(deliverySettings.value.freeAbove)))
const freightCents = computed(() => {
  if (!freightOn.value) return 0
  if (freight.amountTouched && freight.amount != null) return cents(freight.amount)
  return suggestedFreight.value ?? 0
})
async function loadFreightQuote() {
  if (!freightOn.value || !form.customerId || !freightUnit.value) return void (freight.quote = null)
  freight.loading = true
  const { data } = await api.GET('/delivery/quote', { params: { query: { customerId: form.customerId, unitId: freightUnit.value } } })
  freight.loading = false
  freight.quote = (data ?? null) as FreightQuote | null
  const km = freight.quote?.distance.km
  if (!freight.kmTouched && km != null) freight.km = Number(km)
}
watch(() => [form.customerId, freightUnit.value, freightOn.value], (_, old) => {
  // Outro cliente ou outro box: a distância é outra.
  if (old && (old[0] !== form.customerId || old[1] !== freightUnit.value)) {
    freight.kmTouched = false
    freight.km = null
  }
  loadFreightQuote()
}, { immediate: true })
const freightProblems: Record<string, string> = {
  no_routing: 'Sem cálculo automático de distância: informe o km.',
  unit_not_located: 'O endereço do box não foi informado (Configurações → Entrega e frete): informe o km.',
  customer_address: 'O cadastro do cliente está sem endereço completo: informe o km.',
  address_not_found: 'O endereço do cliente não foi achado no mapa: informe o km.',
  no_route: 'Não achamos caminho de carro até o cliente: informe o km.',
  routing_unavailable: 'O serviço de distância não respondeu agora: informe o km.',
}
const freightHint = computed(() => {
  const q = freight.quote
  if (!q) return ''
  if (q.distance.problem) return freightProblems[q.distance.problem] ?? ''
  if (q.distance.km == null) return ''
  const where = q.distance.unitName ? ` do ${q.distance.unitName}` : ''
  return `${Number(q.distance.km).toLocaleString('pt-BR')} km${where} até o cliente (${q.distance.manual ? 'corrigida no cadastro' : 'calculada pelo mapa'})`
})
const kmDiffers = computed(() => freight.km != null && freight.quote != null &&
  (freight.quote.distance.km == null || Number(freight.quote.distance.km) !== freight.km))
async function saveCustomerDistance() {
  if (!form.customerId || !freightUnit.value || freight.km == null) return
  freight.saving = true
  const { error: err } = await api.PUT('/customers/{id}/distances/{unitId}', {
    params: { path: { id: form.customerId, unitId: freightUnit.value } }, body: { km: String(freight.km) },
  })
  freight.saving = false
  if (err) return void toast.add({ title: apiErrorMessage(err), color: 'error' })
  toast.add({ title: 'Distância guardada no cadastro do cliente', color: 'success' })
  await loadFreightQuote()
}

const total = computed(() => goods.value + freightCents.value)
const brl = (c: number) => (c / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
// Preço digitado abaixo da tabela: conta como desconto para o limite do papel.
const belowListTotal = computed(() => rows.value.reduce((a, r) => {
  const l = listPrice(r)
  if (l == null || r.unitPrice == null) return a
  return a + Math.max(0, Math.round((r.quantity ?? 0) * cents(l)) - rowGross(r))
}, 0))
const discountPct = computed(() => subtotal.value ? (discount.value / subtotal.value * 100).toLocaleString('pt-BR', { maximumFractionDigits: 1 }) : '0')

// --- Cliente: bloqueado e condição padrão ------------------------------------------------
const customer = ref<{ status: string, blockedReason: string | null, termId: number | null, termName: string | null } | null>(null)
watch(() => form.customerId, async (id, old) => {
  customer.value = null
  credit.value = null
  if (!id) return void (priceTable.value = null)
  api.GET('/customers/{id}/credit', { params: { path: { id } } }).then(({ data }) => { credit.value = (data ?? null) as CustomerCredit | null })
  const { data } = await api.GET('/customers/{id}', { params: { path: { id } } })
  if (!data) return
  const t = data.defaultPaymentTerm
  customer.value = { status: data.status, blockedReason: data.blockedReason ?? null, termId: t?.id ?? null, termName: t?.name ?? null }
  priceTable.value = data.priceTable?.active ? data.priceTable.name : null
  // Cliente novo escolhido: a condição passa a ser a dele (se tiver).
  if (old !== undefined && t) form.paymentTermId = t.id
}, { immediate: true })
// Outro cliente, outra tabela: refaz os preços sugeridos (os digitados ficam).
watch(() => form.customerId, (_, old) => {
  if (old === undefined) return
  for (const r of rows.value) loadQuotes(r)
})

// --- Crédito do cliente ------------------------------------------------------------------
const auth = useAuthStore()
// A parte a prazo desta venda (à vista em dinheiro, pix ou cartão não conta).
const onCredit = computed(() => {
  const prazo = !cash.value || ['credit', 'boleto', 'check'].includes(form.paymentMethod)
  return prazo ? total.value : 0
})
// Ao alterar, o que esta venda já devia está no saldo do cliente.
const ownOpen = computed(() => props.sale ? cents(Number(props.sale.total)) : 0)
// Parcela vencida bloqueia a venda a prazo (o gerente libera).
const hasOverdue = computed(() => !!credit.value && Number(credit.value.overdue) > 0)
const overdueBlock = computed(() => hasOverdue.value && !!onCredit.value)
const overLimit = computed(() => {
  const c = credit.value
  if (!c || c.available == null || !onCredit.value) return false
  return onCredit.value > cents(Number(c.available)) + ownOpen.value
})

const isCounter = computed(() => form.channel === 'counter')
watch(() => form.channel, (c) => {
  if (c !== 'counter') form.deliverNow = false
})
const canDeliverNow = computed(() => !props.sale && isCounter.value && form.deliveryMode === 'pickup')

// --- Parcelas (prévia) -----------------------------------------------------------------
const termsData = useNuxtData<{ id: number, days: number[], name: string }[]>('payment-terms-active')
// Pedido do site de cliente com parcela vencida: já começa à vista (resposta 5.7).
if (wo?.cashOnly) {
  const stop = watch(() => termsData.data.value, (terms) => {
    const t = terms?.find(t => t.days.length === 1 && t.days[0] === 0)
    if (!t) return
    form.paymentTermId = t.id
    queueMicrotask(() => stop())
  }, { immediate: true })
}
const effectiveTerm = computed(() => {
  const id = form.paymentTermId ?? customer.value?.termId ?? null
  return id ? termsData.data.value?.find(t => t.id === id) ?? null : null
})
const days = computed(() => effectiveTerm.value?.days ?? [0])
const cash = computed(() => days.value.length === 1 && days.value[0] === 0)
const preview = ref<{ number: number, dueDate: string, amount: string }[]>([])
let previewTimer: ReturnType<typeof setTimeout> | undefined
async function loadPreview() {
  if (total.value <= 0) return void (preview.value = [])
  const { data } = await api.GET('/payment-terms/schedule', {
    params: { query: { days: days.value, amount: (total.value / 100).toFixed(2), date: props.sale ? props.sale.soldAt.slice(0, 10) : undefined } },
  })
  preview.value = data?.installments ?? []
}
watch([total, days], () => {
  clearTimeout(previewTimer)
  previewTimer = setTimeout(loadPreview, 300)
}, { immediate: true })
onScopeDispose(() => clearTimeout(previewTimer))
const methodItems = computed(() => [
  { value: 'auto' as const, label: cash.value ? 'Dinheiro (padrão à vista)' : 'A prazo (padrão)' },
  ...Object.entries(paymentMethodLabels).map(([value, label]) => ({ value: value as Method, label })),
])

// --- Salvar ------------------------------------------------------------------------------
async function save() {
  error.value = ''
  const filled = rows.value.filter(r => r.product)
  if (!filled.length) return void (error.value = 'Adicione pelo menos um produto')
  for (const r of filled) {
    if (!r.quantity || r.quantity <= 0) return void (error.value = `Informe a quantidade de ${r.product!.displayName}`)
    if (r.unitPrice == null) return void (error.value = `Informe o preço de ${r.product!.displayName}`)
    if (rowTotal(r) < 0) return void (error.value = `O desconto de ${r.product!.displayName} é maior que o valor do item`)
  }
  if (!form.customerId && !isCounter.value) return void (error.value = 'Escolha o cliente (só a venda de balcão pode ser sem cliente)')
  if (freightOn.value && freight.km == null) return void (error.value = 'Informe a distância até o cliente (km) para calcular o frete')
  saving.value = true
  const body = {
    unitId: form.unitId ?? undefined,
    customerId: form.customerId ?? undefined,
    channel: form.channel,
    deliveryMode: form.deliveryMode,
    deliveryDate: form.deliveryDate || undefined,
    paymentTermId: form.paymentTermId ?? undefined,
    paymentMethod: form.paymentMethod === 'auto' ? undefined : form.paymentMethod,
    notes: form.notes.trim() || undefined,
    freight: freightOn.value && freight.km != null
      ? {
          km: String(freight.km),
          amount: freight.amountTouched && freight.amount != null ? freight.amount.toFixed(2) : undefined,
          fromUnitId: freight.fromUnit ?? undefined,
        }
      : undefined,
    items: filled.map(r => ({
      productId: r.product!.id,
      line: r.line,
      unitKind: (r.unit.startsWith('pk:') ? 'packaging' : r.unit) as 'stock' | 'kg' | 'packaging',
      packagingId: r.unit.startsWith('pk:') ? Number(r.unit.slice(3)) : undefined,
      quantity: String(r.quantity),
      unitPrice: (r.unitPrice ?? 0).toFixed(2),
      discount: r.discount ? r.discount.toFixed(2) : undefined,
    })),
  }
  const res = props.sale
    ? await api.PUT('/sales/{id}', { params: { path: { id: props.sale.id } }, body: { ...body, version: props.sale.version } })
    : await api.POST('/sales', { body: { ...body, deliverNow: canDeliverNow.value && form.deliverNow, webOrderId: wo?.id, inboxOrderId: io?.id } })
  saving.value = false
  if (res.error) {
    error.value = apiErrorMessage(res.error)
    return
  }
  dirtyGuard = false
  toast.add({
    title: props.sale ? 'Venda alterada' : `Venda nº ${res.data.number} registrada`,
    description: wo ? `Pedido do site nº ${wo.id} confirmado: o cliente recebe um e-mail.` : io ? `O pedido recebido nº ${io.id} agora segue esta venda.` : undefined,
    color: 'success',
  })
  await navigateTo(`/app/sales?venda=${res.data.id}`)
}

let dirtyGuard = true
useUnsavedChangesGuard(() => dirtyGuard && !saving.value && rows.value.some(r => r.product))
</script>

<template>
  <UDashboardPanel id="sale-form">
    <template #header>
      <AppNavbar :title="sale ? `Alterar venda nº ${sale.number}` : wo ? `Confirmar pedido do site nº ${wo.id}` : io ? `Venda do pedido nº ${io.id}` : 'Nova venda'">
        <template #right>
          <UButton type="submit" form="sale-form" :label="sale ? 'Salvar' : 'Registrar venda'" icon="i-lucide-check" :loading="saving" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <form id="sale-form" class="mx-auto w-full max-w-5xl space-y-5" @submit.prevent="save">
        <UAlert
          v-if="wo"
          color="info"
          variant="subtle"
          icon="i-lucide-globe"
          :title="`Pedido do site nº ${wo.id} de ${wo.customerName}`"
          :description="`Confira os itens e os preços${wo.unpricedCount ? ' (os que estavam a confirmar já vêm com o preço de hoje)' : ''} e escolha a forma de pagamento. Ao registrar, o pedido fica confirmado e o cliente recebe um e-mail.`"
          data-testid="sale-from-web-order"
        />
        <!-- O pedido como chegou, à vista enquanto se lança -->
        <UPageCard v-if="io" variant="subtle" data-testid="sale-from-inbox">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <p class="flex items-center gap-2 font-medium text-highlighted">
                <UIcon :name="inboxSourceIcons[io.source]" class="size-4 shrink-0 text-muted" />
                <span class="truncate">Pedido nº {{ io.id }} · {{ inboxSourceLabels[io.source] }} · {{ inboxWho }}<template v-if="proposalUsed"> · itens e preços da proposta {{ proposalUsed }}</template></span>
              </p>
              <p class="text-xs text-muted">
                Recebido {{ formatWhen(io.receivedAt) }}. Lance os itens conferindo com o pedido. Ao registrar, o pedido fica ligado a esta venda.
              </p>
            </div>
            <UButton :icon="showOriginal ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" color="neutral" variant="ghost" size="sm" :aria-label="showOriginal ? 'Esconder o pedido' : 'Mostrar o pedido'" @click="showOriginal = !showOriginal" />
          </div>
          <div v-if="showOriginal" class="mt-3 space-y-2">
            <p v-if="io.subject" class="text-sm font-medium text-highlighted">
              {{ io.subject }}
            </p>
            <div v-if="io.body" class="max-h-64 overflow-y-auto whitespace-pre-wrap rounded-lg bg-default p-3 text-sm">
              {{ io.body }}
            </div>
            <div v-if="io.attachments?.length" class="flex flex-wrap gap-2">
              <a
                v-for="a in io.attachments"
                :key="a.id"
                :href="`/api/inbox/${io.id}/attachments/${a.id}`"
                target="_blank"
                rel="noopener"
                class="flex max-w-full items-center gap-2 rounded-lg border border-default bg-default px-2 py-1 text-sm hover:border-primary"
              >
                <img v-if="a.contentType.startsWith('image/')" :src="`/api/inbox/${io.id}/attachments/${a.id}`" :alt="a.filename" class="size-8 rounded object-cover">
                <UIcon v-else name="i-lucide-paperclip" class="size-4 text-muted" />
                <span class="truncate">{{ a.filename }}</span>
              </a>
            </div>
          </div>
        </UPageCard>
        <!-- Cliente e entrega -->
        <UPageCard variant="subtle">
          <div class="grid grid-cols-6 gap-3">
            <UFormField v-if="boxes.multi.value" label="Box" help="O estoque sai deste box" class="col-span-6 sm:col-span-2">
              <USelect v-model="form.unitId" :items="boxes.items()" class="w-full" data-testid="sale-unit" />
            </UFormField>
            <UFormField label="Canal" class="col-span-6 sm:col-span-2">
              <USelect v-model="form.channel" :items="Object.entries(saleChannelLabels).map(([value, label]) => ({ value, label }))" class="w-full" data-testid="sale-channel" />
            </UFormField>
            <UFormField label="Cliente" :help="isCounter ? 'Vazio = consumidor no balcão' : undefined" class="col-span-6 sm:col-span-4">
              <PartySelect v-model="form.customerId" source="customers" :current="sale?.customer ?? (wo ? { id: wo.customerId, name: wo.customerName } : io?.customer ? { id: io.customer.id, name: io.customer.name } : null)" placeholder="Buscar cliente" data-testid="sale-customer" />
            </UFormField>
            <div v-if="credit && (credit.creditLimit != null || Number(credit.openBalance))" class="col-span-6 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm" data-testid="sale-customer-credit">
              <span class="text-muted">Deve:</span>
              <span class="font-medium text-highlighted">{{ brl(cents(Number(credit.openBalance))) }}</span>
              <template v-if="credit.creditLimit != null">
                <span class="text-muted">· limite {{ brl(cents(Number(credit.creditLimit))) }} · disponível</span>
                <span class="font-medium" :class="Number(credit.available) < 0 ? 'text-error' : 'text-highlighted'">{{ brl(cents(Number(credit.available))) }}</span>
              </template>
              <UBadge v-if="Number(credit.overdue)" :label="`${brl(cents(Number(credit.overdue)))} vencido`" color="error" variant="subtle" />
            </div>
            <UAlert
              v-if="hasOverdue"
              class="col-span-6"
              :color="overdueBlock && !auth.can('credit.override') ? 'error' : 'warning'"
              variant="subtle"
              icon="i-lucide-shield-alert"
              :title="`O cliente tem ${brl(cents(Number(credit!.overdue)))} vencido`"
              :description="!overdueBlock ? 'Venda a prazo bloqueada: esta venda está à vista.' : auth.can('credit.override') ? 'Venda a prazo só com liberação. Você pode liberar: a venda fica registrada como liberada por você.' : 'Venda a prazo bloqueada. Venda à vista ou peça a liberação do gerente.'"
              data-testid="overdue-alert"
            />
            <UAlert
              v-else-if="overLimit"
              class="col-span-6"
              :color="auth.can('credit.override') ? 'warning' : 'error'"
              variant="subtle"
              icon="i-lucide-shield-alert"
              title="Esta venda a prazo passa do limite de crédito do cliente"
              :description="auth.can('credit.override') ? 'Você pode liberar: a venda fica registrada como liberada por você.' : 'Só o gerente pode liberar. Venda à vista ou reduza o valor.'"
              data-testid="credit-alert"
            />
            <p v-if="priceTable" class="col-span-6 text-sm text-muted" data-testid="customer-price-table">
              Tabela de preço do cliente: <span class="font-medium text-highlighted">{{ priceTable }}</span>
            </p>
            <UAlert
              v-if="customer && customer.status !== 'active'"
              class="col-span-6"
              color="error"
              variant="subtle"
              icon="i-lucide-ban"
              :title="customer.status === 'blocked' ? 'Cliente bloqueado: não pode comprar' : 'Cliente inativo'"
              :description="customer.blockedReason ?? undefined"
            />
            <UFormField label="Entrega" class="col-span-6 sm:col-span-2">
              <URadioGroup v-model="form.deliveryMode" orientation="horizontal" :items="Object.entries(deliveryModeLabels).map(([value, label]) => ({ value, label }))" />
            </UFormField>
            <UFormField :label="form.deliveryMode === 'delivery' ? 'Data da entrega' : 'Data da retirada'" class="col-span-6 sm:col-span-2">
              <UInput v-model="form.deliveryDate" type="date" class="w-full" />
            </UFormField>
            <div v-if="canDeliverNow" class="col-span-6 flex items-end sm:col-span-2">
              <UCheckbox v-model="form.deliverNow" label="Cliente leva agora (já entregue)" data-testid="deliver-now" />
            </div>
            <!-- Frete por km -->
            <div v-if="freightOn" class="col-span-6 grid grid-cols-1 gap-3 rounded-xl border border-default p-3 sm:grid-cols-[10rem_12rem_minmax(0,1fr)]" data-testid="sale-freight">
              <UFormField v-if="originItems.length > 1" label="Sai de" help="O box de onde sai o caminhão" class="sm:col-span-3 sm:w-72">
                <USelect
                  :model-value="freightUnit ?? undefined"
                  :items="originItems"
                  class="w-full"
                  data-testid="freight-origin"
                  @update:model-value="(v: number) => { freight.fromUnit = v }"
                />
              </UFormField>
              <UFormField label="Distância (km)" :help="deliverySettings?.roundTrip ? 'Só ida; cobra ida e volta' : 'Só ida'">
                <UInputNumber
                  :model-value="freight.km ?? undefined"
                  :step-snapping="false"
                  :min="0"
                  :step="0.1"
                  :format-options="{ maximumFractionDigits: 1 }"
                  placeholder="km"
                  class="w-full"
                  aria-label="Distância em km"
                  data-testid="freight-km"
                  @update:model-value="(v: number | null | undefined) => { freight.km = v ?? null; freight.kmTouched = true }"
                />
              </UFormField>
              <UFormField label="Frete" :help="freightFree ? 'Grátis: pedido acima do valor' : suggestedFreight != null ? `Pela regra: ${brl(suggestedFreight)}` : undefined">
                <MoneyInput
                  :model-value="freight.amountTouched ? freight.amount : (suggestedFreight != null ? suggestedFreight / 100 : null)"
                  placeholder="Frete"
                  class="w-full"
                  aria-label="Valor do frete"
                  data-testid="freight-amount"
                  @update:model-value="(v: number | null | undefined) => { freight.amount = v ?? null; freight.amountTouched = v != null }"
                />
              </UFormField>
              <div class="flex min-w-0 flex-col justify-center gap-1 text-sm">
                <p v-if="freight.loading" class="text-muted">
                  Calculando a distância…
                </p>
                <p v-else-if="freightHint" :class="freight.quote?.distance.problem ? 'text-warning' : 'text-muted'" data-testid="freight-hint">
                  {{ freightHint }}
                </p>
                <p v-else-if="!form.customerId" class="text-muted">
                  Escolha o cliente para calcular a distância.
                </p>
                <p v-if="deliverySettings?.pricePerKm" class="text-xs text-muted">
                  {{ brl(cents(Number(deliverySettings.pricePerKm))) }}/km<template v-if="Number(deliverySettings.minimumFee)">
                    · mínimo {{ brl(cents(Number(deliverySettings.minimumFee))) }}
                  </template>
                </p>
                <div class="flex flex-wrap gap-2">
                  <UButton
                    v-if="kmDiffers && form.customerId && auth.can('sales.edit')"
                    label="Guardar este km no cadastro do cliente"
                    icon="i-lucide-save"
                    size="xs"
                    color="neutral"
                    variant="outline"
                    :loading="freight.saving"
                    data-testid="freight-save-km"
                    @click="saveCustomerDistance"
                  />
                  <UButton
                    v-if="freight.amountTouched"
                    label="Voltar ao valor da regra"
                    icon="i-lucide-undo-2"
                    size="xs"
                    color="neutral"
                    variant="ghost"
                    @click="freight.amountTouched = false; freight.amount = null"
                  />
                </div>
              </div>
            </div>
          </div>
        </UPageCard>

        <!-- Itens -->
        <UPageCard title="Itens" variant="subtle">
          <ul class="space-y-3">
            <li
              v-for="(row, i) in rows"
              :key="row.key"
              class="grid grid-cols-12 gap-2 rounded-xl border bg-default p-3"
              :class="row.line === 'select' ? 'border-success/60 ring-1 ring-success/30' : 'border-default'"
              data-testid="sale-row"
            >
              <div class="col-span-12 lg:col-span-4">
                <ProductPicker :model-value="row.product" data-testid="sale-product" @update:model-value="pickProduct(row, $event)" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <USelect :model-value="row.unit" :items="unitItems(row)" :disabled="!row.info" class="w-full" aria-label="Vendido por" @update:model-value="changeUnit(row, String($event))" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <UInputNumber :step-snapping="false" v-model="row.quantity" :min="0" :step="1" :format-options="{ maximumFractionDigits: 3 }" class="w-full" aria-label="Quantidade" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <MoneyInput :model-value="row.unitPrice" :color="belowList(row) ? 'warning' : undefined" :highlight="belowList(row)" @update:model-value="typePrice(row, $event ?? null)" placeholder="Preço" class="w-full" aria-label="Preço unitário" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <MoneyInput v-model="row.discount" placeholder="Desconto" class="w-full" aria-label="Desconto" />
              </div>
              <div class="col-span-12 flex items-center justify-between gap-2 text-sm">
                <div class="min-w-0 text-muted">
                  <p v-if="unitHint(row)">
                    {{ unitHint(row) }}
                  </p>
                  <p v-if="stockHint(row)" :class="overStock(row) ? 'text-warning' : ''" data-testid="stock-hint">
                    {{ stockHint(row) }}<template v-if="overStock(row)">
                      · acima do estoque (vende assim mesmo)
                    </template>
                  </p>
                  <p :class="belowList(row) ? 'text-warning' : ''" data-testid="price-hint">
                    {{ priceHint(row) }}<template v-if="belowList(row)">
                      · abaixo: conta como desconto
                    </template>
                  </p>
                  <p v-if="unpricedFromOrder(row)" class="font-medium text-info" data-testid="web-order-unpriced">
                    O cliente pediu com preço a confirmar: confira o preço.
                  </p>
                </div>
                <div class="flex items-center gap-2">
                  <USwitch
                    v-if="row.info?.selectEligible"
                    :model-value="row.line === 'select'"
                    label="Faisão Select"
                    color="success"
                    size="sm"
                    data-testid="sale-row-select"
                    @update:model-value="changeLine(row, $event)"
                  />
                  <span class="font-semibold text-highlighted" data-testid="row-total">{{ brl(rowTotal(row)) }}</span>
                  <UButton v-if="rows.length > 1" icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" aria-label="Tirar item" @click="rows.splice(i, 1)" />
                </div>
              </div>
            </li>
          </ul>
          <UButton label="Adicionar produto" icon="i-lucide-plus" color="neutral" variant="outline" class="w-fit" data-testid="add-row" @click="rows.push(emptyRow())" />

          <dl class="ml-auto w-full max-w-xs space-y-1 text-sm">
            <template v-if="belowListTotal">
              <div class="flex justify-between">
                <dt class="text-muted">
                  Pela tabela
                </dt>
                <dd>{{ brl(subtotal + belowListTotal) }}</dd>
              </div>
              <div class="flex justify-between text-warning" data-testid="below-list">
                <dt>Abaixo da tabela</dt>
                <dd>− {{ brl(belowListTotal) }}</dd>
              </div>
            </template>
            <div class="flex justify-between">
              <dt class="text-muted">
                Subtotal
              </dt>
              <dd>{{ brl(subtotal) }}</dd>
            </div>
            <div v-if="discount" class="flex justify-between">
              <dt class="text-muted">
                Desconto ({{ discountPct }}%)
              </dt>
              <dd>− {{ brl(discount) }}</dd>
            </div>
            <div v-if="freightOn" class="flex justify-between" data-testid="sale-freight-total">
              <dt class="text-muted">
                Frete<template v-if="freight.km != null">
                  ({{ (deliverySettings?.roundTrip ? freight.km * 2 : freight.km).toLocaleString('pt-BR') }} km)
                </template>
              </dt>
              <dd>{{ brl(freightCents) }}</dd>
            </div>
            <div class="flex justify-between border-t border-default pt-1 text-base font-bold text-highlighted">
              <dt>Total</dt>
              <dd data-testid="sale-total">
                {{ brl(total) }}
              </dd>
            </div>
          </dl>
        </UPageCard>

        <!-- Pagamento -->
        <UPageCard title="Pagamento" variant="subtle">
          <div class="grid grid-cols-6 gap-3">
            <UFormField label="Condição" :help="!form.paymentTermId && customer?.termName ? `Vazio = a do cliente (${customer.termName})` : 'Vazio = à vista'" class="col-span-6 sm:col-span-3">
              <PaymentTermSelect v-model="form.paymentTermId" />
            </UFormField>
            <UFormField label="Forma de pagamento" class="col-span-6 sm:col-span-3">
              <USelect v-model="form.paymentMethod" :items="methodItems" class="w-full" />
            </UFormField>
          </div>
          <ul v-if="preview.length" class="divide-y divide-default text-sm" data-testid="installments-preview">
            <li v-for="p in preview" :key="p.number" class="flex justify-between py-1.5">
              <span class="text-muted">{{ preview.length > 1 ? `${p.number}ª parcela` : 'Parcela única' }} · vence {{ formatDate(`${p.dueDate}T12:00:00`) }}</span>
              <span class="font-medium text-highlighted">{{ brl(cents(Number(p.amount))) }}</span>
            </li>
          </ul>
          <UFormField label="Observações">
            <UTextarea v-model="form.notes" :rows="2" autoresize class="w-full" />
          </UFormField>
        </UPageCard>

        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" data-testid="sale-error" />
        <div class="flex justify-end">
          <UButton type="submit" :label="sale ? 'Salvar' : 'Registrar venda'" icon="i-lucide-check" size="lg" :loading="saving" />
        </div>
      </form>
    </template>
  </UDashboardPanel>
</template>
