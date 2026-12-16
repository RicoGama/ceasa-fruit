<script setup lang="ts">
import type { LotDetail } from '~/types'

// Detalhe de um lote: de onde veio, quanto tem, o caminho (movimentações) e
// as ações: perda, contagem, trocar de local e imprimir a etiqueta. Faisão
// Select: classificar parte do lote (com o checklist da ficha do produto),
// desclassificar e ir do lote de origem para o lote Select e vice-versa.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ lotId: number | null }>()

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('stock.edit'))
const canClassify = computed(() => auth.can('select.classify'))

// O lote mostrado: começa no que a tela pediu e pode ir para o Select / origem.
const shownId = ref<number | null>(props.lotId)
watch(() => props.lotId, (v) => { shownId.value = v })
const lot = ref<LotDetail | null>(null)
async function load() {
  if (!shownId.value) return
  const { data } = await api.GET('/stock/lots/{id}', { params: { path: { id: shownId.value } } })
  lot.value = (data ?? null) as LotDetail | null
}
watch(() => [open.value, shownId.value], () => { if (open.value) load() }, { immediate: true })
useRealtime('stock', (ev) => { if (open.value && (ev.id === shownId.value || ev.id === lot.value?.selectLot?.id || ev.id === lot.value?.parentLotId)) load() })
function show(id: number) {
  action.value = null
  shownId.value = id
}
const isSelect = computed(() => lot.value?.line === 'select')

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
// Mudar de local só dentro do box do lote (de um box para outro é transferência).
const boxesState = useUnits()
const locationItems = computed(() => (locations.value ?? []).filter(l => !lot.value || l.unitId === lot.value.unit.id).map(l => ({ value: l.id, label: l.name })))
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

// --- Faisão Select ---------------------------------------------------------------------------
const selectAction = ref<'classify' | 'declassify' | null>(null)
const sel = reactive({ quantity: null as number | null, checked: [] as string[], notes: '' })
const selBusy = ref(false)
const selError = ref('')
const allChecked = computed(() => (lot.value?.selectCriteria ?? []).every(c => sel.checked.includes(c)))
function startSelect(a: 'classify' | 'declassify') {
  action.value = null
  selectAction.value = a
  selError.value = ''
  Object.assign(sel, { quantity: null, checked: [], notes: '' })
}
function toggleCriterion(c: string, on: boolean) {
  sel.checked = on ? [...sel.checked, c] : sel.checked.filter(x => x !== c)
}
async function confirmSelect() {
  const l = lot.value
  if (!l || !selectAction.value) return
  if (!sel.quantity || sel.quantity <= 0) return void (selError.value = 'Informe a quantidade')
  if (selectAction.value === 'classify' && !allChecked.value) return void (selError.value = 'Confira todos os critérios da ficha antes de classificar')
  selBusy.value = true
  selError.value = ''
  const notes = sel.notes.trim() || undefined
  const res = selectAction.value === 'classify'
    ? await api.POST('/stock/lots/{id}/select', { params: { path: { id: l.id } }, body: { quantity: String(sel.quantity), criteria: sel.checked, notes } })
    : await api.POST('/stock/lots/{id}/unselect', { params: { path: { id: l.id } }, body: { quantity: String(sel.quantity), notes } })
  selBusy.value = false
  if (res.error) return void (selError.value = apiErrorMessage(res.error))
  const classified = selectAction.value === 'classify'
  selectAction.value = null
  lot.value = (isSelect.value ? res.data!.selectLot : res.data!.lot) as LotDetail
  if (classified) {
    const s = res.data!.selectLot
    toast.add({
      title: `${qty(String(sel.quantity))} classificadas como Faisão Select`,
      description: `Foram para o lote ${s.code}. Cole a etiqueta Select nelas.`,
      color: 'success',
      actions: [{ label: 'Imprimir etiquetas', icon: 'i-lucide-printer', onClick: () => { window.open(`/app/stock/labels?lots=${s.id}&copies=${sel.quantity}`, '_blank') } }],
    })
  }
  else {
    toast.add({ title: 'Caixas desclassificadas', description: `Voltaram para o lote ${lot.value.parentCode}.`, color: 'success' })
  }
}
</script>

<template>
  <USlideover v-model:open="open" :title="lot ? `Lote ${lot.code}` : 'Lote'" :ui="{ content: 'sm:max-w-lg' }">
    <template #body>
      <div v-if="lot" class="space-y-5" data-testid="lot-detail">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="flex flex-wrap items-center gap-2 text-lg font-bold text-highlighted">
              {{ lot.product.name }}
              <UBadge v-if="isSelect" label="Faisão Select" color="primary" variant="solid" size="sm" data-testid="lot-select-badge" />
            </p>
            <p v-if="isSelect && lot.parentLotId" class="text-sm text-muted">
              Classificado do lote
              <ULink class="text-primary" data-testid="lot-parent-link" @click="show(lot.parentLotId)">
                {{ lot.parentCode }}
              </ULink>
            </p>
            <p v-if="lot.transferredFrom" class="text-sm text-muted" data-testid="lot-transferred-from">
              Veio de outro box (lote {{ lot.transferredFrom }})
            </p>
            <p class="text-sm text-muted">
              {{ lot.supplier.name }} · {{ purchaseModeLabels[lot.purchaseMode] }}{{ lot.consignmentCommission ? ` ${Number(lot.consignmentCommission).toLocaleString('pt-BR')}%` : '' }}
            </p>
          </div>
          <div class="flex flex-col items-end gap-1">
            <UBadge :label="lotStateLabels[lot.state]" :color="lotStateColors[lot.state]" variant="subtle" size="lg" />
            <UBadge v-if="lot.holdReason" label="Em avaliação" color="warning" variant="solid" size="sm" icon="i-lucide-shield-alert" />
            <UBadge v-if="lot.priorityReason" label="Sai antes" color="info" variant="solid" size="sm" icon="i-lucide-arrow-up-circle" />
          </div>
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
              {{ lot.location.name }}<template v-if="boxesState.multi.value">
                · {{ lot.unit.name }}
              </template>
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
            <UButton v-if="boxesState.multi.value && Number(lot.balance)" label="Mandar para outro box" icon="i-lucide-truck" size="sm" color="neutral" variant="ghost" :to="`/app/stock/transfers/new?lote=${lot.id}`" data-testid="lot-transfer" />
          </template>
          <AuditHistoryButton entity-type="lot" :entity-id="lot.id" :title="`Lote ${lot.code}`" />
        </div>

        <StockLotQuality :lot="lot" :can-edit="canEdit" @updated="l => { lot = l }" />

        <!-- Faisão Select -->
        <div v-if="lot.selectEligible || isSelect" class="space-y-3 rounded-xl border border-primary/30 bg-primary/5 p-3" data-testid="lot-select">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <p class="text-sm font-medium text-highlighted">
              Faisão Select
            </p>
            <template v-if="canClassify">
              <UButton
                v-if="!isSelect"
                label="Classificar Select"
                icon="i-lucide-badge-check"
                size="sm"
                :disabled="!Number(lot.balance) || !lot.selectCriteria.length"
                data-testid="lot-classify"
                @click="startSelect('classify')"
              />
              <UButton
                v-else
                label="Desclassificar"
                icon="i-lucide-undo-2"
                size="sm"
                color="warning"
                variant="outline"
                :disabled="!Number(lot.balance)"
                data-testid="lot-declassify"
                @click="startSelect('declassify')"
              />
            </template>
          </div>
          <p v-if="!isSelect && lot.selectLot" class="text-sm text-muted">
            Lote Select deste lote:
            <ULink class="font-medium text-primary" data-testid="lot-select-link" @click="show(lot.selectLot.id)">
              {{ lot.selectLot.code }}
            </ULink>
            · {{ qty(lot.selectLot.balance) }} em estoque
          </p>
          <p v-else-if="!isSelect && !lot.selectCriteria.length" class="text-sm text-muted">
            O produto ainda não tem a ficha Select (os critérios). Preencha no cadastro do produto para classificar.
          </p>
          <p v-else-if="!isSelect" class="text-sm text-muted">
            Nenhuma caixa deste lote foi classificada ainda.
          </p>

          <div v-if="selectAction" class="space-y-3 rounded-lg border border-default bg-default p-3">
            <p class="font-medium text-highlighted">
              {{ selectAction === 'classify' ? 'Quantas passaram nos critérios?' : `Quantas voltam para o lote ${lot.parentCode}?` }}
            </p>
            <UFormField :label="`Quantidade (${unit}) · saldo ${qty(lot.balance)}`">
              <UInputNumber v-model="sel.quantity" :step-snapping="false" :min="0" :max="Number(lot.balance)" :step="1" :format-options="{ maximumFractionDigits: 3 }" class="w-full" aria-label="Quantidade" />
            </UFormField>
            <fieldset v-if="selectAction === 'classify'" class="space-y-2">
              <legend class="mb-1 text-sm text-default">
                Critérios da ficha (confira todos)
              </legend>
              <UCheckbox
                v-for="c in lot.selectCriteria"
                :key="c"
                :model-value="sel.checked.includes(c)"
                :label="c"
                data-testid="lot-criterion"
                @update:model-value="v => toggleCriterion(c, !!v)"
              />
            </fieldset>
            <UFormField :label="selectAction === 'classify' ? 'Observações' : 'Motivo'">
              <UInput v-model="sel.notes" class="w-full" :placeholder="selectAction === 'declassify' ? 'Ex.: perdeu o padrão' : undefined" />
            </UFormField>
            <UAlert v-if="selError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="selError" />
            <div class="flex justify-end gap-2">
              <UButton label="Voltar" color="neutral" variant="ghost" size="sm" @click="selectAction = null" />
              <UButton
                :label="selectAction === 'classify' ? 'Classificar' : 'Desclassificar'"
                size="sm"
                icon="i-lucide-check"
                :loading="selBusy"
                :disabled="selectAction === 'classify' && !allChecked"
                data-testid="lot-select-confirm"
                @click="confirmSelect"
              />
            </div>
          </div>

          <ul v-if="lot.classifications.length" class="divide-y divide-default text-sm" data-testid="lot-classifications">
            <li v-for="c in lot.classifications" :key="c.id" class="py-1.5">
              <span class="text-default">{{ c.direction === 'classify' ? 'Classificou' : 'Desclassificou' }} {{ qty(c.quantity) }}</span>
              <span class="text-muted">
                · {{ c.lotCode }} → {{ c.selectCode }} · {{ formatDateTime(c.createdAt) }} · {{ c.createdBy ?? 'Sistema' }}
                <template v-if="c.criteria.length"> · conferiu {{ c.criteria.join(', ') }}</template>
                <template v-if="c.notes"> · {{ c.notes }}</template>
              </span>
            </li>
          </ul>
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
                  <template v-if="m.relatedLot"> · {{ m.kind === 'select_out' ? 'para' : 'de' }} {{ m.relatedLot }}</template>
                  <template v-if="m.transfer"> · <NuxtLink :to="`/app/stock/transfers?t=${m.transferId}`" class="text-primary">{{ m.transfer }}</NuxtLink></template>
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
