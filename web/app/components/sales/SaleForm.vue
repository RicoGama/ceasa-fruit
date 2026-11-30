<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'
import type { SaleDetail } from '~/types'

// Nova venda / pedido, ou alteração de um pedido ainda confirmado.
//   <SalesSaleForm :sale="null" />   (nova)
//   <SalesSaleForm :sale="venda" />  (alterar)
// Os totais aqui são só para conferência: quem calcula de verdade é a API.
const props = defineProps<{ sale: SaleDetail | null }>()

const api = useApi()
const toast = useToast()

type Channel = keyof typeof saleChannelLabels
type Method = keyof typeof paymentMethodLabels
interface ProductInfo {
  stockUnit: keyof typeof stockUnitLabels
  sellsByWeight: boolean
  nominalWeightKg: string | null
  packagings: { id: number, name: string, quantity: string | null }[]
}
interface Row {
  key: number
  product: PickedProduct | null
  info: ProductInfo | null
  unit: string // 'stock' | 'kg' | 'pk:<id>'
  quantity: number | null
  unitPrice: number | null
  discount: number | null
}

const today = () => new Date().toLocaleDateString('sv-SE')
let nextKey = 1
const emptyRow = (): Row => ({ key: nextKey++, product: null, info: null, unit: 'stock', quantity: 1, unitPrice: null, discount: null })

const s = props.sale
const form = reactive({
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
const saving = ref(false)
const error = ref('')

// --- Produtos de cada linha --------------------------------------------------------------
const infoCache = new Map<number, ProductInfo>()
async function productInfo(id: number): Promise<ProductInfo | null> {
  if (infoCache.has(id)) return infoCache.get(id)!
  const { data } = await api.GET('/products/{id}', { params: { path: { id } } })
  if (!data) return null
  const info: ProductInfo = {
    stockUnit: data.stockUnit, sellsByWeight: data.sellsByWeight, nominalWeightKg: data.nominalWeightKg ?? null,
    packagings: (data.packagings ?? []).map(p => ({ id: p.id, name: p.name, quantity: p.quantity ?? null })),
  }
  infoCache.set(id, info)
  return info
}
async function pickProduct(row: Row, p: PickedProduct | null) {
  row.product = p
  row.info = p ? await productInfo(p.id) : null
  row.unit = 'stock'
}
function unitItems(row: Row) {
  const i = row.info
  if (!i) return [{ value: 'stock', label: 'Unidade' }]
  const out: { value: string, label: string }[] = [{ value: 'stock', label: stockUnitLabels[i.stockUnit] }]
  if (i.sellsByWeight && i.stockUnit !== 'kg') out.push({ value: 'kg', label: 'Quilo (kg)' })
  for (const p of i.packagings) out.push({ value: `pk:${p.id}`, label: p.name })
  return out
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
    unit: it.unitKind === 'packaging' ? `pk:${it.packagingId}` : it.unitKind,
    quantity: Number(it.quantity),
    unitPrice: Number(it.unitPrice),
    discount: Number(it.discount) || null,
  })))
}

// --- Totais -----------------------------------------------------------------------------
const cents = (n: number | null) => Math.round((n ?? 0) * 100)
const rowGross = (r: Row) => Math.round((r.quantity ?? 0) * cents(r.unitPrice))
const rowTotal = (r: Row) => rowGross(r) - cents(r.discount)
const subtotal = computed(() => rows.value.reduce((a, r) => a + rowGross(r), 0))
const discount = computed(() => rows.value.reduce((a, r) => a + cents(r.discount), 0))
const total = computed(() => subtotal.value - discount.value)
const brl = (c: number) => (c / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const discountPct = computed(() => subtotal.value ? (discount.value / subtotal.value * 100).toLocaleString('pt-BR', { maximumFractionDigits: 1 }) : '0')

// --- Cliente: bloqueado e condição padrão ------------------------------------------------
const customer = ref<{ status: string, blockedReason: string | null, termId: number | null, termName: string | null } | null>(null)
watch(() => form.customerId, async (id, old) => {
  customer.value = null
  if (!id) return
  const { data } = await api.GET('/customers/{id}', { params: { path: { id } } })
  if (!data) return
  const t = data.defaultPaymentTerm
  customer.value = { status: data.status, blockedReason: data.blockedReason ?? null, termId: t?.id ?? null, termName: t?.name ?? null }
  // Cliente novo escolhido: a condição passa a ser a dele (se tiver).
  if (old !== undefined && t) form.paymentTermId = t.id
}, { immediate: true })

const isCounter = computed(() => form.channel === 'counter')
watch(() => form.channel, (c) => {
  if (c !== 'counter') form.deliverNow = false
})
const canDeliverNow = computed(() => !props.sale && isCounter.value && form.deliveryMode === 'pickup')

// --- Parcelas (prévia) -----------------------------------------------------------------
const termsData = useNuxtData<{ id: number, days: number[], name: string }[]>('payment-terms-active')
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
  saving.value = true
  const body = {
    customerId: form.customerId ?? undefined,
    channel: form.channel,
    deliveryMode: form.deliveryMode,
    deliveryDate: form.deliveryDate || undefined,
    paymentTermId: form.paymentTermId ?? undefined,
    paymentMethod: form.paymentMethod === 'auto' ? undefined : form.paymentMethod,
    notes: form.notes.trim() || undefined,
    items: filled.map(r => ({
      productId: r.product!.id,
      unitKind: (r.unit.startsWith('pk:') ? 'packaging' : r.unit) as 'stock' | 'kg' | 'packaging',
      packagingId: r.unit.startsWith('pk:') ? Number(r.unit.slice(3)) : undefined,
      quantity: String(r.quantity),
      unitPrice: (r.unitPrice ?? 0).toFixed(2),
      discount: r.discount ? r.discount.toFixed(2) : undefined,
    })),
  }
  const res = props.sale
    ? await api.PUT('/sales/{id}', { params: { path: { id: props.sale.id } }, body: { ...body, version: props.sale.version } })
    : await api.POST('/sales', { body: { ...body, deliverNow: canDeliverNow.value && form.deliverNow } })
  saving.value = false
  if (res.error) {
    error.value = apiErrorMessage(res.error)
    return
  }
  dirtyGuard = false
  toast.add({ title: props.sale ? 'Venda alterada' : `Venda nº ${res.data.number} registrada`, color: 'success' })
  await navigateTo(`/app/sales?venda=${res.data.id}`)
}

let dirtyGuard = true
useUnsavedChangesGuard(() => dirtyGuard && !saving.value && rows.value.some(r => r.product))
</script>

<template>
  <UDashboardPanel id="sale-form">
    <template #header>
      <AppNavbar :title="sale ? `Alterar venda nº ${sale.number}` : 'Nova venda'">
        <template #right>
          <UButton type="submit" form="sale-form" :label="sale ? 'Salvar' : 'Registrar venda'" icon="i-lucide-check" :loading="saving" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <form id="sale-form" class="mx-auto w-full max-w-5xl space-y-5" @submit.prevent="save">
        <!-- Cliente e entrega -->
        <UPageCard variant="subtle">
          <div class="grid grid-cols-6 gap-3">
            <UFormField label="Canal" class="col-span-6 sm:col-span-2">
              <USelect v-model="form.channel" :items="Object.entries(saleChannelLabels).map(([value, label]) => ({ value, label }))" class="w-full" data-testid="sale-channel" />
            </UFormField>
            <UFormField label="Cliente" :help="isCounter ? 'Vazio = consumidor no balcão' : undefined" class="col-span-6 sm:col-span-4">
              <PartySelect v-model="form.customerId" source="customers" :current="sale?.customer" placeholder="Buscar cliente" data-testid="sale-customer" />
            </UFormField>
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
          </div>
        </UPageCard>

        <!-- Itens -->
        <UPageCard title="Itens" variant="subtle">
          <ul class="space-y-3">
            <li
              v-for="(row, i) in rows"
              :key="row.key"
              class="grid grid-cols-12 gap-2 rounded-xl border border-default bg-default p-3"
              data-testid="sale-row"
            >
              <div class="col-span-12 lg:col-span-4">
                <ProductPicker :model-value="row.product" data-testid="sale-product" @update:model-value="pickProduct(row, $event)" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <USelect v-model="row.unit" :items="unitItems(row)" :disabled="!row.info" class="w-full" aria-label="Vendido por" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <UInputNumber :step-snapping="false" v-model="row.quantity" :min="0" :step="1" :format-options="{ maximumFractionDigits: 3 }" class="w-full" aria-label="Quantidade" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <UInputNumber :step-snapping="false" v-model="row.unitPrice" :min="0" :step="1" :format-options="{ style: 'currency', currency: 'BRL' }" placeholder="Preço" class="w-full" aria-label="Preço unitário" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <UInputNumber :step-snapping="false" v-model="row.discount" :min="0" :step="1" :format-options="{ style: 'currency', currency: 'BRL' }" placeholder="Desconto" class="w-full" aria-label="Desconto" />
              </div>
              <div class="col-span-12 flex items-center justify-between gap-2 text-sm">
                <span class="text-muted">{{ unitHint(row) }}</span>
                <div class="flex items-center gap-2">
                  <span class="font-semibold text-highlighted" data-testid="row-total">{{ brl(rowTotal(row)) }}</span>
                  <UButton v-if="rows.length > 1" icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" aria-label="Tirar item" @click="rows.splice(i, 1)" />
                </div>
              </div>
            </li>
          </ul>
          <UButton label="Adicionar produto" icon="i-lucide-plus" color="neutral" variant="outline" class="w-fit" data-testid="add-row" @click="rows.push(emptyRow())" />

          <dl class="ml-auto w-full max-w-xs space-y-1 text-sm">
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
