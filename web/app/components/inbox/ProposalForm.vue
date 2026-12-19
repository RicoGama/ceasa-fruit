<script setup lang="ts">
import type { components } from '~/types/api'
import type { PickedProduct } from '~/components/ProductPicker.vue'

// Proposta de preços para um pedido da caixa: começa com o que foi pedido no
// site (ou com a proposta anterior, para revisar), com o preço de hoje
// sugerido. O vendedor ajusta, define validade e entrega, e manda por e-mail
// (e/ou copia o texto para o WhatsApp).
type Proposal = components['schemas']['Proposal']
type PriceQuote = components['schemas']['PriceQuote']
type ProductUnits = NonNullable<Awaited<ReturnType<ReturnType<typeof useProductUnits>['load']>>>

const open = defineModel<boolean>('open', { default: false })
// request: o que a pessoa mandou, para responder olhando o pedido.
const props = defineProps<{ inboxId: number, customerId: number | null, request?: { title: string, body: string | null } }>()
const showRequest = ref(true)
const emit = defineEmits<{ sent: [p: Proposal] }>()

const api = useApi()
const toast = useToast()
const units = useProductUnits()

interface Row {
  key: number
  product: PickedProduct | null
  info: ProductUnits | null
  unit: string
  line: 'conventional' | 'select'
  quantity: number | null
  unitPrice: number | null
  quotes: PriceQuote[]
  priceTouched: boolean
}
let nextKey = 1
const emptyRow = (): Row => ({ key: nextKey++, product: null, info: null, unit: 'stock', line: 'conventional', quantity: 1, unitPrice: null, quotes: [], priceTouched: false })

const rows = ref<Row[]>([])
const form = reactive({
  validUntil: '', deliveryMode: 'pickup' as 'pickup' | 'delivery', freight: null as number | null,
  paymentTermId: null as number | null, notes: '', recipientName: '', email: '', sendEmail: true,
})
const from = ref<'previous' | 'requested' | 'empty'>('empty')
const notFound = ref<string[]>([])
const loading = ref(false)
const saving = ref(false)

async function loadDraft() {
  loading.value = true
  const { data } = await api.GET('/inbox/{id}/proposal-draft', { params: { path: { id: props.inboxId } } })
  loading.value = false
  if (!data) return
  from.value = data.from
  notFound.value = data.notFound ?? []
  Object.assign(form, {
    validUntil: data.validUntil, deliveryMode: data.deliveryMode, freight: null, paymentTermId: null,
    notes: data.notes ?? '', recipientName: data.recipientName ?? '', email: data.recipientEmail ?? '', sendEmail: !!data.recipientEmail,
  })
  rows.value = data.items.map(it => ({
    ...emptyRow(),
    product: { id: it.productId, displayName: it.productName },
    unit: joinUnit(it.unitKind, it.packagingId),
    line: it.line,
    quantity: Number(it.quantity),
    unitPrice: it.unitPrice != null ? Number(it.unitPrice) : null,
    priceTouched: it.unitPrice != null && data.from === 'previous',
  }))
  if (!rows.value.length) rows.value = [emptyRow()]
  for (const r of rows.value) {
    if (!r.product) continue
    r.info = await units.load(r.product.id)
    await loadQuotes(r)
  }
}
watch(open, (v) => { if (v) loadDraft() }, { immediate: true })

async function loadQuotes(row: Row) {
  if (!row.product) return void (row.quotes = [])
  const { data } = await api.GET('/prices/quote', { params: { query: { productId: row.product.id, customerId: props.customerId ?? undefined, line: row.line } } })
  row.quotes = data?.items ?? []
  if (!row.priceTouched && row.unitPrice == null) row.unitPrice = suggested(row)
}
function suggested(row: Row) {
  const { unitKind, packagingId } = splitUnit(row.unit)
  const q = row.quotes.find(x => x.unitKind === unitKind && (x.packagingId ?? undefined) === packagingId)
  return q?.price != null ? Number(q.price) : null
}
async function pickProduct(row: Row, p: PickedProduct | null) {
  row.product = p
  row.info = p ? await units.load(p.id) : null
  row.unit = 'stock'
  row.line = 'conventional'
  row.priceTouched = false
  row.unitPrice = null
  await loadQuotes(row)
}
async function toggleSelect(row: Row) {
  row.line = row.line === 'select' ? 'conventional' : 'select'
  row.priceTouched = false
  row.unitPrice = null
  await loadQuotes(row)
}
function changeUnit(row: Row, unit: string) {
  row.unit = unit
  if (!row.priceTouched) row.unitPrice = suggested(row)
}
function typePrice(row: Row, v: number | null) {
  if (v === row.unitPrice) return
  row.unitPrice = v
  row.priceTouched = true
}

const lineTotal = (r: Row) => (r.quantity ?? 0) * (r.unitPrice ?? 0)
const subtotal = computed(() => rows.value.reduce((a, r) => a + lineTotal(r), 0))
const total = computed(() => subtotal.value + (form.deliveryMode === 'delivery' ? (form.freight ?? 0) : 0))
const brl = (n: number) => n.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const missingPrice = computed(() => rows.value.some(r => r.product && r.unitPrice == null))

const deliveryItems = [{ value: 'pickup', label: 'Retirada no box' }, { value: 'delivery', label: 'Entrega' }]

async function send() {
  const items = rows.value.filter(r => r.product && (r.quantity ?? 0) > 0)
  if (!items.length) return void toast.add({ title: 'Coloque pelo menos um produto', color: 'warning' })
  if (items.some(r => r.unitPrice == null)) return void toast.add({ title: 'Falta o preço de algum produto', color: 'warning' })
  if (form.sendEmail && !form.email.trim()) return void toast.add({ title: 'Informe o e-mail ou desmarque o envio por e-mail', color: 'warning' })
  saving.value = true
  const { data, error } = await api.POST('/inbox/{id}/proposals', {
    params: { path: { id: props.inboxId } },
    body: {
      items: items.map((r) => {
        const { unitKind, packagingId } = splitUnit(r.unit)
        return { productId: r.product!.id, line: r.line, unitKind, packagingId, quantity: String(r.quantity), unitPrice: r.unitPrice!.toFixed(2) }
      }),
      validUntil: form.validUntil,
      deliveryMode: form.deliveryMode,
      freight: form.deliveryMode === 'delivery' && form.freight ? form.freight.toFixed(2) : undefined,
      paymentTermId: form.paymentTermId ?? undefined,
      notes: form.notes.trim() || undefined,
      recipientName: form.recipientName.trim() || undefined,
      email: form.sendEmail ? form.email.trim() : undefined,
    },
  })
  saving.value = false
  if (error) return void toast.add({ title: 'Não foi possível enviar a proposta', description: apiErrorMessage(error), color: 'error' })
  toast.add({ title: form.sendEmail ? `Proposta enviada para ${form.email.trim()}` : 'Proposta registrada', description: form.sendEmail ? undefined : 'Copie o texto para mandar pelo WhatsApp.', color: 'success' })
  emit('sent', data as Proposal)
  open.value = false
}
</script>

<template>
  <UModal v-model:open="open" :title="from === 'previous' ? 'Revisar a proposta' : 'Responder com preços'" description="O preço vai só para quem pediu. Preço sugerido: o de hoje (ou a tabela do cliente)." :ui="{ content: request ? 'sm:max-w-6xl' : 'sm:max-w-3xl' }">
    <template #body>
      <div :class="request ? 'grid gap-5 lg:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]' : ''">
      <!-- O pedido, à vista enquanto se responde -->
      <aside v-if="request" class="min-w-0 lg:sticky lg:top-0 lg:self-start" data-testid="proposal-request">
        <button type="button" class="flex w-full items-center justify-between gap-2 text-left text-sm font-semibold text-highlighted lg:pointer-events-none" @click="showRequest = !showRequest">
          <span class="flex min-w-0 items-center gap-2"><UIcon name="i-lucide-inbox" class="size-4 shrink-0 text-muted" /><span class="truncate">{{ request.title }}</span></span>
          <UIcon :name="showRequest ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'" class="size-4 shrink-0 text-muted lg:hidden" />
        </button>
        <div v-show="showRequest" class="mt-2 max-h-64 overflow-y-auto whitespace-pre-wrap rounded-xl bg-elevated/60 p-4 text-sm text-default lg:block lg:max-h-[calc(100dvh-16rem)]">
          {{ request.body || 'Sem texto: veja os anexos no pedido.' }}
        </div>
      </aside>
      <div v-if="loading" class="space-y-2">
        <USkeleton v-for="i in 3" :key="i" class="h-12 rounded-lg" />
      </div>
      <div v-else class="min-w-0 space-y-5" data-testid="proposal-form">
        <p v-if="from === 'requested'" class="text-sm text-muted">
          Os itens vieram do que a pessoa pediu no site. Confira com o pedido.
        </p>
        <UAlert
          v-if="notFound.length"
          color="warning"
          variant="subtle"
          icon="i-lucide-search-x"
          title="Não achamos no cadastro (lance à mão)"
          :description="notFound.join(' · ')"
          data-testid="proposal-not-found"
        />
        <p v-else-if="from === 'empty' && request" class="text-sm text-muted">
          Monte os itens olhando o pedido: busque cada produto e coloque a quantidade.
        </p>
        <p v-else-if="from === 'previous'" class="text-sm text-muted">
          Partindo da proposta anterior: ajuste e envie a nova versão (a anterior fica guardada).
        </p>

        <!-- Itens -->
        <div class="space-y-3">
          <div v-for="(r, i) in rows" :key="r.key" class="grid grid-cols-12 gap-2 rounded-xl border border-default p-3" data-testid="proposal-row">
            <div class="col-span-12 sm:col-span-5">
              <ProductPicker :model-value="r.product" @update:model-value="pickProduct(r, $event)" />
            </div>
            <div class="col-span-6 sm:col-span-3">
              <USelect :model-value="r.unit" :items="units.options(r.info)" :disabled="!r.info" class="w-full" aria-label="Vendido por" @update:model-value="changeUnit(r, String($event))" />
            </div>
            <div class="col-span-6 sm:col-span-2">
              <UInputNumber v-model="r.quantity" :step-snapping="false" :min="0" :step="1" :format-options="{ maximumFractionDigits: 3 }" class="w-full" aria-label="Quantidade" />
            </div>
            <div class="col-span-6 sm:col-span-2">
              <MoneyInput :model-value="r.unitPrice" placeholder="Preço" class="w-full" aria-label="Preço unitário" data-testid="proposal-price" @update:model-value="typePrice(r, $event ?? null)" />
            </div>
            <div class="col-span-6 flex items-center justify-end gap-1 sm:col-span-12">
              <UButton
                v-if="r.info?.selectEligible"
                :label="r.line === 'select' ? 'Faisão Select' : 'Convencional'"
                size="xs"
                :color="r.line === 'select' ? 'warning' : 'neutral'"
                variant="outline"
                @click="toggleSelect(r)"
              />
              <span v-if="r.product && r.unitPrice == null" class="text-xs text-warning">sem preço hoje</span>
              <span class="ml-auto text-sm font-semibold tabular-nums text-highlighted">{{ brl(lineTotal(r)) }}</span>
              <UButton icon="i-lucide-trash-2" size="xs" color="neutral" variant="ghost" aria-label="Tirar item" @click="rows.splice(i, 1)" />
            </div>
          </div>
          <UButton label="Adicionar produto" icon="i-lucide-plus" size="sm" color="neutral" variant="outline" @click="rows.push(emptyRow())" />
        </div>

        <!-- Condições -->
        <div class="grid gap-3 sm:grid-cols-2">
          <UFormField label="Válida até" help="Hortifrúti muda de preço todo dia.">
            <UInput v-model="form.validUntil" type="date" class="w-full" data-testid="proposal-valid" />
          </UFormField>
          <UFormField label="Entrega">
            <USelect v-model="form.deliveryMode" :items="deliveryItems" class="w-full" />
          </UFormField>
          <UFormField v-if="form.deliveryMode === 'delivery'" label="Frete">
            <MoneyInput v-model="form.freight" placeholder="R$ 0,00" class="w-full" />
          </UFormField>
          <UFormField label="Pagamento">
            <PaymentTermSelect v-model="form.paymentTermId" />
          </UFormField>
          <UFormField label="Observação" class="sm:col-span-2">
            <UTextarea v-model="form.notes" :rows="2" class="w-full" placeholder="Ex.: preço para pagamento à vista; entrega até 6h" />
          </UFormField>
        </div>

        <!-- Para quem -->
        <div class="space-y-3 rounded-xl bg-elevated/50 p-3">
          <div class="grid gap-3 sm:grid-cols-2">
            <UFormField label="Para">
              <UInput v-model="form.recipientName" class="w-full" placeholder="Nome de quem pediu" />
            </UFormField>
            <UFormField label="E-mail">
              <UInput v-model="form.email" type="email" class="w-full" :disabled="!form.sendEmail" data-testid="proposal-email" />
            </UFormField>
          </div>
          <UCheckbox v-model="form.sendEmail" label="Mandar por e-mail agora (senão, só registra; o texto fica para copiar no WhatsApp)" />
        </div>
      </div>
      </div>
    </template>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-3">
        <p class="text-sm">
          <span class="text-muted">Total: </span><strong class="text-lg tabular-nums text-highlighted" data-testid="proposal-total">{{ brl(total) }}</strong>
        </p>
        <div class="flex gap-2">
          <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
          <UButton :label="form.sendEmail ? 'Enviar proposta' : 'Registrar proposta'" icon="i-lucide-send" :loading="saving" :disabled="loading || missingPrice" data-testid="proposal-send" @click="send" />
        </div>
      </div>
    </template>
  </UModal>
</template>
