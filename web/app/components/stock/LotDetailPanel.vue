<script setup lang="ts">
import type { LotDetail } from '~/types'

// Detalhe de um lote: de onde veio, quanto tem, o caminho (movimentações) e
// as ações: perda, contagem, trocar de local e imprimir a etiqueta.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ lotId: number | null }>()

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('stock.edit'))

const lot = ref<LotDetail | null>(null)
async function load() {
  if (!props.lotId) return
  const { data } = await api.GET('/stock/lots/{id}', { params: { path: { id: props.lotId } } })
  lot.value = (data ?? null) as LotDetail | null
}
watch(() => [open.value, props.lotId], () => { if (open.value) load() }, { immediate: true })
useRealtime('stock', (ev) => { if (open.value && ev.id === props.lotId) load() })

const unit = computed(() => lot.value ? stockUnitShort[lot.value.stockUnit as keyof typeof stockUnitShort] ?? '' : '')
const qty = (s: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${unit.value}`
const date = (s: string) => formatDate(`${s}T12:00:00`)
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

// --- Ações --------------------------------------------------------------------------------
const action = ref<'loss' | 'count' | 'move' | null>(null)
const form = reactive({ quantity: null as number | null, reason: 'damaged', notes: '', locationId: undefined as number | undefined })
const busy = ref(false)
const error = ref('')
const { data: locations } = await useAsyncData('stock-locations-active', async () => {
  const { data } = await api.GET('/stock-locations')
  return (data?.items ?? []).filter(l => l.active)
})
const locationItems = computed(() => (locations.value ?? []).map(l => ({ value: l.id, label: l.name })))
const reasonItems = Object.entries(lossReasonLabels).map(([value, label]) => ({ value, label }))

function start(a: 'loss' | 'count' | 'move') {
  action.value = a
  error.value = ''
  Object.assign(form, { quantity: a === 'count' ? Number(lot.value?.balance) : null, reason: 'damaged', notes: '', locationId: lot.value?.location.id })
}

async function confirm() {
  const l = lot.value
  if (!l || !action.value) return
  busy.value = true
  error.value = ''
  const notes = form.notes.trim() || undefined
  const res = action.value === 'loss'
    ? await api.POST('/stock/lots/{id}/loss', { params: { path: { id: l.id } }, body: { quantity: String(form.quantity ?? 0), reason: form.reason as 'damaged', notes } })
    : action.value === 'count'
      ? await api.POST('/stock/lots/{id}/count', { params: { path: { id: l.id } }, body: { counted: String(form.quantity ?? 0), notes } })
      : await api.PUT('/stock/lots/{id}/location', { params: { path: { id: l.id } }, body: { locationId: form.locationId!, version: l.version } })
  busy.value = false
  if (res.error) return void (error.value = apiErrorMessage(res.error))
  lot.value = res.data as LotDetail
  toast.add({ title: action.value === 'loss' ? 'Perda registrada' : action.value === 'count' ? 'Contagem registrada' : 'Lote mudou de local', color: 'success' })
  action.value = null
}

function printLabel() {
  if (lot.value) window.open(`/app/stock/labels?lots=${lot.value.id}`, '_blank')
}
</script>

<template>
  <USlideover v-model:open="open" :title="lot ? `Lote ${lot.code}` : 'Lote'" :ui="{ content: 'sm:max-w-lg' }">
    <template #body>
      <div v-if="lot" class="space-y-5" data-testid="lot-detail">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="text-lg font-bold text-highlighted">
              {{ lot.product.name }}
            </p>
            <p class="text-sm text-muted">
              {{ lot.supplier.name }} · {{ purchaseModeLabels[lot.purchaseMode] }}{{ lot.consignmentCommission ? ` ${Number(lot.consignmentCommission).toLocaleString('pt-BR')}%` : '' }}
            </p>
          </div>
          <UBadge :label="lotStateLabels[lot.state]" :color="lotStateColors[lot.state]" variant="subtle" size="lg" />
        </div>

        <dl class="grid grid-cols-2 gap-3 text-sm">
          <div>
            <dt class="text-muted">
              Saldo
            </dt>
            <dd class="text-xl font-bold text-highlighted" data-testid="lot-balance">
              {{ qty(lot.balance) }}
            </dd>
            <dd class="text-xs text-muted">
              de {{ qty(lot.quantity) }} recebidos
            </dd>
          </div>
          <div>
            <dt class="text-muted">
              Entrada
            </dt>
            <dd class="flex items-center gap-2 font-medium text-highlighted">
              {{ date(lot.receivedOn) }} <StockWeekdayChip :weekday="lot.weekday" />
            </dd>
            <dd class="text-xs text-muted">
              {{ ageText(lot.ageDays) }}<template v-if="lot.expiresOn">
                · vence {{ date(lot.expiresOn) }}
              </template>
            </dd>
          </div>
          <div>
            <dt class="text-muted">
              Local
            </dt>
            <dd class="font-medium text-highlighted">
              {{ lot.location.name }}
            </dd>
          </div>
          <div v-if="lot.avgWeightKg">
            <dt class="text-muted">
              Peso médio
            </dt>
            <dd class="font-medium text-highlighted">
              {{ Number(lot.avgWeightKg).toLocaleString('pt-BR', { maximumFractionDigits: 3 }) }} kg por {{ unit }}
            </dd>
          </div>
          <div v-if="lot.unitCost">
            <dt class="text-muted">
              Custo
            </dt>
            <dd class="font-medium text-highlighted">
              {{ money(lot.unitCost) }} por {{ unit }}
            </dd>
          </div>
          <div v-if="lot.documentNumber">
            <dt class="text-muted">
              Nota / romaneio
            </dt>
            <dd class="font-medium text-highlighted">
              {{ lot.documentNumber }}
            </dd>
          </div>
        </dl>

        <div class="flex flex-wrap gap-2">
          <UButton label="Imprimir etiqueta" icon="i-lucide-printer" size="sm" color="neutral" variant="outline" @click="printLabel" />
          <template v-if="canEdit">
            <UButton label="Perda" icon="i-lucide-trash" size="sm" color="warning" variant="outline" :disabled="!Number(lot.balance)" data-testid="lot-loss" @click="start('loss')" />
            <UButton label="Contar" icon="i-lucide-clipboard-check" size="sm" color="neutral" variant="outline" data-testid="lot-count" @click="start('count')" />
            <UButton label="Trocar de local" icon="i-lucide-move" size="sm" color="neutral" variant="ghost" @click="start('move')" />
          </template>
          <AuditHistoryButton entity-type="lot" :entity-id="lot.id" :title="`Lote ${lot.code}`" />
        </div>

        <div v-if="action" class="space-y-3 rounded-xl border border-default p-3">
          <p class="font-medium text-highlighted">
            {{ action === 'loss' ? 'Registrar perda' : action === 'count' ? 'Quanto tem no lote agora?' : 'Para onde o lote foi?' }}
          </p>
          <div class="grid gap-3 sm:grid-cols-2">
            <UFormField v-if="action !== 'move'" :label="action === 'loss' ? `Quantidade perdida (${unit})` : `Contado (${unit})`">
              <UInputNumber v-model="form.quantity" :step-snapping="false" :min="0" :step="1" :format-options="{ maximumFractionDigits: 3 }" class="w-full" :aria-label="action === 'loss' ? 'Quantidade perdida' : 'Quantidade contada'" />
            </UFormField>
            <UFormField v-if="action === 'loss'" label="Motivo">
              <USelect v-model="form.reason" :items="reasonItems" class="w-full" />
            </UFormField>
            <UFormField v-if="action === 'move'" label="Local" class="sm:col-span-2">
              <USelect v-model="form.locationId" :items="locationItems" class="w-full" />
            </UFormField>
            <UFormField v-if="action !== 'move'" label="Observações" class="sm:col-span-2">
              <UInput v-model="form.notes" class="w-full" />
            </UFormField>
          </div>
          <p v-if="action === 'count' && form.quantity != null && form.quantity !== Number(lot.balance)" class="text-sm text-warning">
            Diferença de {{ (form.quantity - Number(lot.balance)).toLocaleString('pt-BR', { signDisplay: 'always', maximumFractionDigits: 3 }) }} {{ unit }}: vira um ajuste de contagem.
          </p>
          <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
          <div class="flex justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" size="sm" @click="action = null" />
            <UButton label="Confirmar" size="sm" icon="i-lucide-check" :loading="busy" data-testid="lot-confirm" @click="confirm" />
          </div>
        </div>

        <div>
          <p class="mb-2 text-sm font-medium text-highlighted">
            Caminho do lote
          </p>
          <ul class="divide-y divide-default text-sm">
            <li v-for="m in lot.movements" :key="m.id" class="flex justify-between gap-3 py-1.5">
              <span class="min-w-0">
                <span class="text-default">{{ stockMovementLabels[m.kind] }}</span>
                <span class="text-muted">
                  <template v-if="m.saleNumber"> · venda nº {{ m.saleNumber }}</template>
                  <template v-if="m.reason"> · {{ lossReasonLabels[m.reason] }}</template>
                  <template v-if="m.notes"> · {{ m.notes }}</template>
                  · {{ formatDateTime(m.createdAt) }} · {{ m.createdBy ?? 'Sistema' }}
                </span>
              </span>
              <span class="shrink-0 font-medium" :class="Number(m.quantity) < 0 ? 'text-error' : 'text-success'">
                {{ Number(m.quantity) > 0 ? '+' : '' }}{{ qty(m.quantity) }}
              </span>
            </li>
          </ul>
        </div>
      </div>
    </template>
  </USlideover>
</template>
