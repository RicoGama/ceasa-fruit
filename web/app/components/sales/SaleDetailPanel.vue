<script setup lang="ts">
import type { Invoice, PalletMovement, Receipt, SaleDetail, Shortage } from '~/types'
import type { InstallmentToReceive } from '~/components/finance/ReceiveDialog.vue'

// Detalhe de uma venda: itens, pagamento e os botões do que pode acontecer
// agora (a API diz quais em `actions`).
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ saleId: number | null, canEdit: boolean }>()

// Com mais de um box, mostra de qual box é a venda.
const boxesState = useUnits()
const api = useApi()
const toast = useToast()

const auth = useAuthStore()
const sale = ref<SaleDetail | null>(null)
const receipts = ref<Receipt[]>([])
const invoice = ref<Invoice | null>(null)
// Pedido confirmado sem estoque livre para tudo: mostra o que falta.
const shortage = ref<Shortage | null>(null)
async function loadShortage() {
  shortage.value = null
  if (sale.value?.status !== 'confirmed') return
  const { data } = await api.GET('/stock/shortages', { params: { query: { saleId: sale.value.id } } })
  shortage.value = (data?.items[0] ?? null) as Shortage | null
}
async function load() {
  if (!props.saleId) return
  const id = props.saleId
  const [s, r, n] = await Promise.all([
    api.GET('/sales/{id}', { params: { path: { id } } }),
    api.GET('/sales/{id}/receipts', { params: { path: { id } } }),
    auth.can('invoices.view') ? api.GET('/sales/{id}/invoice', { params: { path: { id } } }) : Promise.resolve({ data: undefined }),
  ])
  sale.value = (s.data ?? null) as SaleDetail | null
  receipts.value = (r.data?.items ?? []) as Receipt[]
  invoice.value = (n.data?.invoice ?? null) as Invoice | null
  loadPallets()
  loadShortage()
}

// --- Pallets que saíram com a venda (e voltaram) -------------------------------------------
const pallets = ref<PalletMovement[]>([])
const palletOpen = ref(false)
const canPallets = computed(() => auth.can('stock.edit') && !!sale.value?.customer && sale.value.status !== 'cancelled')
async function loadPallets() {
  if (!props.saleId || !(auth.can('stock.view') || auth.can('sales.view'))) return
  const { data } = await api.GET('/pallets/movements', { params: { query: { saleId: props.saleId, limit: 50 } } })
  pallets.value = (data?.items ?? []) as PalletMovement[]
}
const palletsOut = computed(() => pallets.value.filter(m => !m.cancelledAt)
  .reduce((n, m) => n + (m.kind === 'lent' ? m.quantity : m.kind === 'returned' ? -m.quantity : 0), 0))

// --- Nota fiscal ---------------------------------------------------------------------
const invoiceOpen = ref(false)
const generating = ref(false)
async function generateInvoice() {
  const v = sale.value
  if (!v) return
  generating.value = true
  const { data, error } = await api.POST('/sales/{id}/invoice', { params: { path: { id: v.id } }, body: {} })
  generating.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  invoice.value = data as Invoice
  invoiceOpen.value = true
}
watch(() => [open.value, props.saleId], () => { if (open.value) load() }, { immediate: true })
useRealtime('sales', (ev) => { if (open.value && ev.id === props.saleId) load() })
useRealtime('receivables', (ev) => { if (open.value && ev.id === props.saleId) load() })
useRealtime('invoices', () => { if (open.value) load() })

// --- Receber e estornar ------------------------------------------------------------------
const canReceive = computed(() => auth.can('receivables.edit') || auth.can('cash.operate'))
const receiveOpen = ref(false)
const toReceive = ref<InstallmentToReceive | null>(null)
const remaining = (p: SaleDetail['installments'][number]) => Number(p.amount) - Number(p.paidAmount)
function startReceive(p: SaleDetail['installments'][number]) {
  const v = sale.value!
  toReceive.value = {
    id: p.id, saleNumber: v.number, number: p.number, installments: v.installments.length,
    remaining: remaining(p).toFixed(2), method: p.method, customerName: v.customer?.name, dueDate: p.dueDate,
  }
  receiveOpen.value = true
}
const reversing = ref<number | null>(null)
const reverseReason = ref('')
async function reverse(r: Receipt) {
  if (reversing.value !== r.id) {
    reversing.value = r.id
    reverseReason.value = ''
    return
  }
  const { error } = await api.POST('/receipts/{id}/reverse', { params: { path: { id: r.id } }, body: { reason: reverseReason.value.trim() } })
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  reversing.value = null
  toast.add({ title: 'Recebimento estornado', color: 'success' })
  load()
}

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const qty = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const date = (s: string) => formatDate(`${s}T12:00:00`)

// --- Ações ------------------------------------------------------------------------------
const cancelling = ref(false)
const reason = ref('')
const busy = ref(false)
const actionError = ref('')

// Separar, ou entregar sem separar antes: passa pela lista de separação,
// que mostra de que pilha tirar e dá a baixa no estoque.
const separateOpen = ref(false)
const separateAction = ref<'separate' | 'deliver'>('separate')
function separated(s: SaleDetail) {
  sale.value = s
  toast.add({ title: `Venda nº ${s.number}: ${saleStatusLabels[s.status].toLowerCase()}`, color: 'success' })
}

async function run(action: 'separate' | 'deliver' | 'cancel') {
  const v = sale.value
  if (!v) return
  if (action === 'separate' || (action === 'deliver' && v.status === 'confirmed')) {
    separateAction.value = action
    separateOpen.value = true
    return
  }
  if (action === 'cancel' && !cancelling.value) {
    cancelling.value = true
    reason.value = ''
    actionError.value = ''
    return
  }
  busy.value = true
  actionError.value = ''
  const { data, error } = await api.POST('/sales/{id}/status', {
    params: { path: { id: v.id } },
    body: { action, reason: action === 'cancel' ? reason.value.trim() || undefined : undefined, version: v.version },
  })
  busy.value = false
  if (error) {
    actionError.value = apiErrorMessage(error)
    return
  }
  sale.value = data as SaleDetail
  cancelling.value = false
  toast.add({ title: `Venda nº ${v.number}: ${saleStatusLabels[sale.value.status].toLowerCase()}`, color: 'success' })
}
watch(open, () => { cancelling.value = false; actionError.value = '' })
</script>

<template>
  <USlideover v-model:open="open" :title="sale ? `Venda nº ${sale.number}` : 'Venda'" :ui="{ content: 'sm:max-w-xl' }">
    <template #body>
      <div v-if="sale" class="space-y-5" data-testid="sale-detail">
        <UAlert
          v-if="shortage"
          :color="shortage.waiting ? 'info' : 'warning'"
          variant="subtle"
          icon="i-lucide-package-x"
          :title="shortage.waiting ? 'Falta estoque: aguardando reposição' : 'Falta estoque para este pedido'"
          :description="shortage.items.map(i => `${i.product.name}: faltam ${Number(i.short).toLocaleString('pt-BR', { maximumFractionDigits: 3 })}`).join(' · ')"
          :actions="[{ label: 'Ver pedidos com falta', to: '/app/sales/shortages', color: 'neutral', variant: 'outline' }]"
          data-testid="sale-shortage"
        />
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="text-2xl font-bold text-highlighted">
              {{ money(sale.total) }}
            </p>
            <p class="text-sm text-muted">
              <template v-if="boxesState.multi.value"><span data-testid="sale-unit-name">{{ sale.unitName }}</span> · </template>{{ saleChannelLabels[sale.channel] }} · {{ formatDate(sale.soldAt) }}
              <template v-if="sale.salesperson">
                · {{ sale.salesperson }}
              </template>
            </p>
            <NuxtLink v-if="sale.inboxOrderId" :to="`/app/sales/inbox?pedido=${sale.inboxOrderId}`" class="inline-flex items-center gap-1 text-sm text-primary hover:underline" data-testid="sale-inbox-link">
              <UIcon name="i-lucide-inbox" class="size-4" /> Veio do pedido recebido nº {{ sale.inboxOrderId }}
            </NuxtLink>
          </div>
          <UBadge :label="saleStatusLabels[sale.status]" :color="saleStatusColors[sale.status]" variant="subtle" size="lg" data-testid="sale-status" />
        </div>

        <dl class="grid grid-cols-2 gap-3 text-sm">
          <div class="col-span-2">
            <dt class="text-muted">
              Cliente
            </dt>
            <dd class="font-medium text-highlighted">
              <template v-if="sale.customer">
                {{ sale.customer.name }}<span v-if="sale.customer.document" class="text-muted"> · {{ formatDocument(sale.customer.document) }}</span>
              </template>
              <template v-else>
                Consumidor no balcão
              </template>
            </dd>
          </div>
          <div>
            <dt class="text-muted">
              {{ deliveryModeLabels[sale.deliveryMode] }}
            </dt>
            <dd class="font-medium text-highlighted">
              {{ sale.deliveryDate ? date(sale.deliveryDate) : '—' }}
            </dd>
          </div>
          <div>
            <dt class="text-muted">
              Condição
            </dt>
            <dd class="font-medium text-highlighted">
              {{ sale.paymentTerm?.name ?? 'À vista' }}
            </dd>
          </div>
          <div v-if="sale.cancelReason" class="col-span-2">
            <dt class="text-muted">
              Motivo do cancelamento
            </dt>
            <dd class="text-error">
              {{ sale.cancelReason }}
            </dd>
          </div>
          <div v-if="sale.notes" class="col-span-2">
            <dt class="text-muted">
              Observações
            </dt>
            <dd>{{ sale.notes }}</dd>
          </div>
        </dl>

        <!-- Ações -->
        <div v-if="canEdit && (sale.actions.length || sale.editable)" class="flex flex-wrap gap-2">
          <UButton
            v-for="a in sale.actions"
            :key="a"
            :label="saleActionLabels[a as keyof typeof saleActionLabels]"
            :color="a === 'cancel' ? 'warning' : 'primary'"
            :variant="a === 'cancel' ? 'outline' : 'solid'"
            size="sm"
            :loading="busy && !cancelling"
            :data-testid="`sale-action-${a}`"
            @click="run(a as 'separate')"
          />
          <UButton v-if="sale.editable" label="Alterar" :to="`/app/sales/${sale.id}`" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" />
          <AuditHistoryButton entity-type="sale" :entity-id="sale.id" :title="`Venda nº ${sale.number}`" />
        </div>
        <div v-if="cancelling" class="space-y-3 rounded-xl border border-default p-3">
          <UFormField label="Por que a venda está sendo cancelada?">
            <UInput v-model="reason" placeholder="Ex.: cliente desistiu" class="w-full" autofocus data-testid="cancel-reason" />
          </UFormField>
          <div class="flex justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" size="sm" @click="cancelling = false" />
            <UButton label="Cancelar a venda" color="warning" size="sm" icon="i-lucide-ban" :loading="busy" :disabled="!reason.trim()" data-testid="confirm-cancel" @click="run('cancel')" />
          </div>
        </div>
        <UAlert v-if="actionError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="actionError" />

        <!-- Itens -->
        <div>
          <p class="mb-2 text-sm font-medium text-highlighted">
            Itens
          </p>
          <ul class="divide-y divide-default text-sm">
            <li v-for="(it, i) in sale.items" :key="i" class="flex items-start justify-between gap-3 py-2">
              <div class="min-w-0">
                <p class="font-medium text-highlighted">
                  {{ it.productName }}
                  <UBadge v-if="it.line === 'select'" label="Faisão Select" color="success" variant="subtle" size="sm" class="ml-1 align-middle" data-testid="sale-item-select" />
                </p>
                <p class="text-xs text-muted">
                  {{ qty(it.quantity) }} {{ it.unitLabel }} × {{ money(it.unitPrice) }}
                  <span v-if="it.listPrice && Number(it.listPrice) !== Number(it.unitPrice)" :class="Number(it.unitPrice) < Number(it.listPrice) ? 'text-warning' : ''">
                    (tabela {{ money(it.listPrice) }})
                  </span>
                  <template v-if="Number(it.discount)">
                    · desconto {{ money(it.discount) }}
                  </template>
                </p>
                <p v-if="it.lots.length || it.missing" class="mt-1 flex flex-wrap items-center gap-1.5 text-xs text-muted" data-testid="item-lots">
                  <template v-for="l in it.lots" :key="l.lotId">
                    <StockWeekdayChip :weekday="l.weekday" />
                    <span>{{ l.code }} ({{ Number(l.quantity).toLocaleString('pt-BR') }})</span>
                  </template>
                  <span v-if="it.missing" class="text-warning">faltou {{ Number(it.missing).toLocaleString('pt-BR') }} no estoque</span>
                </p>
              </div>
              <span class="shrink-0 font-medium text-highlighted">{{ money(it.total) }}</span>
            </li>
          </ul>
          <dl class="mt-2 space-y-1 border-t border-default pt-2 text-sm">
            <div v-if="Number(sale.discount)" class="flex justify-between">
              <dt class="text-muted">
                Subtotal · desconto
              </dt>
              <dd>{{ money(sale.subtotal) }} · − {{ money(sale.discount) }}</dd>
            </div>
            <div v-if="sale.freight" class="flex justify-between" data-testid="sale-detail-freight">
              <dt class="text-muted">
                Frete<template v-if="sale.freight.km">
                  · {{ Number(sale.freight.km).toLocaleString('pt-BR') }} km{{ sale.freight.roundTrip ? ' (ida e volta)' : '' }}
                </template>
                <template v-if="sale.freight.fromUnit">
                  · sai do {{ sale.freight.fromUnit }}
                </template>
                <span v-if="sale.freight.suggested && sale.freight.suggested !== sale.freight.amount" class="text-xs"> · regra {{ money(sale.freight.suggested) }}</span>
              </dt>
              <dd>{{ money(sale.freight.amount) }}</dd>
            </div>
            <div class="flex justify-between font-bold text-highlighted">
              <dt>Total</dt>
              <dd>{{ money(sale.total) }}</dd>
            </div>
          </dl>
        </div>

        <!-- Parcelas -->
        <div v-if="sale.installments.length">
          <p class="mb-2 text-sm font-medium text-highlighted">
            Pagamento
          </p>
          <ul class="divide-y divide-default text-sm">
            <li v-for="p in sale.installments" :key="p.number" class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-1.5" data-testid="sale-installment">
              <span class="text-muted">{{ sale.installments.length > 1 ? `${p.number}ª` : 'Única' }} · {{ date(p.dueDate) }} · {{ paymentMethodLabels[p.method] }}</span>
              <span class="flex items-center gap-2">
                <UBadge v-if="p.paidAt" label="Quitada" color="success" variant="subtle" size="sm" />
                <UBadge v-else-if="Number(p.paidAmount)" :label="`pago ${money(p.paidAmount)}`" color="info" variant="subtle" size="sm" />
                <span class="font-medium text-highlighted">{{ money(p.amount) }}</span>
                <UButton
                  v-if="canReceive && !p.paidAt && sale.status !== 'cancelled'"
                  label="Receber"
                  size="xs"
                  icon="i-lucide-hand-coins"
                  :data-testid="`receive-${p.number}`"
                  @click="startReceive(p)"
                />
              </span>
            </li>
          </ul>
        </div>
        <!-- Nota fiscal -->
        <div v-if="auth.can('invoices.view') && sale.status !== 'cancelled'" class="rounded-xl border border-default p-3" data-testid="sale-invoice">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="text-sm">
              <p class="font-medium text-highlighted">
                Nota fiscal
              </p>
              <p v-if="invoice" class="text-muted">
                {{ invoiceModelLabels[invoice.model] }}<template v-if="invoice.number"> nº {{ invoice.number }}</template> · {{ invoiceStatusLabels[invoice.status] }}<template v-if="invoice.status === 'draft'">
                  · {{ invoice.ready ? 'pronta para emitir' : `${invoice.issues.filter(i => i.severity === 'error').length} pendência(s)` }}
                </template>
              </p>
              <p v-else class="text-muted">
                Ainda não gerada.
              </p>
            </div>
            <div class="flex gap-2">
              <UButton v-if="invoice" label="Ver nota" size="sm" color="neutral" variant="outline" icon="i-lucide-file-text" data-testid="open-invoice" @click="invoiceOpen = true" />
              <UButton v-else-if="auth.can('invoices.edit')" label="Gerar nota" size="sm" icon="i-lucide-file-plus" :loading="generating" data-testid="generate-invoice" @click="generateInvoice" />
            </div>
          </div>
        </div>

        <!-- Pallets -->
        <div v-if="pallets.length || canPallets" data-testid="sale-pallets">
          <div class="mb-1 flex items-center justify-between gap-2">
            <p class="text-sm font-medium text-highlighted">
              Pallets<span v-if="pallets.length" class="font-normal text-muted"> · {{ palletsOut > 0 ? `${palletsOut} com o cliente` : 'todos voltaram' }}</span>
            </p>
            <UButton v-if="canPallets" label="Lançar pallets" size="xs" icon="i-lucide-layers" color="neutral" variant="outline" data-testid="sale-pallet-new" @click="palletOpen = true" />
          </div>
          <ul v-if="pallets.length" class="divide-y divide-default text-sm">
            <li v-for="m in pallets" :key="m.id" class="flex items-center justify-between gap-2 py-1" :class="m.cancelledAt ? 'text-muted line-through' : ''">
              <span>{{ date(m.occurredOn) }} · {{ palletKindLabels[m.kind].toLowerCase() }}</span>
              <span class="font-medium">{{ m.quantity }}</span>
            </li>
          </ul>
        </div>

        <!-- Recebimentos -->
        <div v-if="receipts.length">
          <p class="mb-2 text-sm font-medium text-highlighted">
            Recebimentos
          </p>
          <ul class="divide-y divide-default text-sm" data-testid="sale-receipts">
            <li v-for="r in receipts" :key="r.id" class="py-1.5">
              <div class="flex flex-wrap items-center justify-between gap-x-3">
                <span :class="r.reversedAt ? 'text-muted line-through' : 'text-default'">
                  {{ date(r.receivedOn) }} · {{ receiptMethodLabels[r.method] }}<template v-if="r.checkNumber"> nº {{ r.checkNumber }}</template>
                  · parcela {{ r.installmentNumber }}
                </span>
                <span class="flex items-center gap-2">
                  <span class="font-medium" :class="r.reversedAt ? 'text-muted line-through' : 'text-highlighted'">{{ money(r.total) }}</span>
                  <UButton v-if="canReceive && !r.reversedAt" label="Estornar" size="xs" color="warning" variant="ghost" @click="reverse(r)" />
                </span>
              </div>
              <p v-if="Number(r.lateFee) || Number(r.interest)" class="text-xs text-muted" data-testid="receipt-late-charges">
                parcela {{ money(r.amount) }}<template v-if="Number(r.lateFee)"> + multa {{ money(r.lateFee) }}</template><template v-if="Number(r.interest)"> + juros {{ money(r.interest) }}</template>
              </p>
              <p v-if="r.card" class="text-xs text-muted" data-testid="receipt-card">
                {{ r.card.acquirerName }} · {{ r.card.modality === 'debit' ? 'débito' : r.card.modality === 'pix' ? 'Pix' : r.card.installments > 1 ? `crédito ${r.card.installments}x` : 'crédito à vista' }}
                · taxa {{ money(r.card.fee) }} · líquido {{ money(r.card.net) }}<template v-if="r.card.authorization"> · NSU {{ r.card.authorization }}</template>
              </p>
              <p class="text-xs text-muted">
                por {{ r.createdBy ?? 'Sistema' }}<template v-if="r.reversedAt">
                  · estornado: {{ r.reverseReason }}
                </template>
              </p>
              <div v-if="reversing === r.id" class="mt-2 flex gap-2">
                <UInput v-model="reverseReason" placeholder="Motivo do estorno" size="sm" class="flex-1" autofocus />
                <UButton label="Estornar" size="sm" color="warning" :disabled="reverseReason.trim().length < 3" @click="reverse(r)" />
                <UButton label="Voltar" size="sm" color="neutral" variant="ghost" @click="reversing = null" />
              </div>
            </li>
          </ul>
        </div>
      </div>
      <FinanceReceiveDialog v-model:open="receiveOpen" :installment="toReceive" @received="load" />
      <StockPalletDialog
        v-model:open="palletOpen"
        :preset="sale ? { kind: 'lent', saleId: sale.id, saleNumber: sale.number, party: sale.customer ? { id: sale.customer.id, name: sale.customer.name } : null } : null"
        @saved="loadPallets"
      />
      <FiscalInvoicePanel v-model:open="invoiceOpen" :invoice-id="invoice?.id ?? null" @changed="(i) => invoice = i" />
      <SalesSeparateDialog v-model:open="separateOpen" :sale="sale" :action="separateAction" @done="separated" />
    </template>
  </USlideover>
</template>
