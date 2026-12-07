<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'receivables.view' })
useHead({ title: 'Cartões a receber · CEASA Fruit' })

// Cartões a receber e conciliação: quando cada maquininha vai depositar o que
// foi recebido em cartão (e Pix pela maquininha), já sem a taxa; e marcar o
// que caiu na conta, conferindo com o extrato da credenciadora. Atrasado =
// passou a data e não foi marcado; diferença = caiu valor diferente.

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canSettle = computed(() => auth.can('receivables.edit'))

const iso = (d: Date) => d.toLocaleDateString('sv-SE')
const addDays = (d: Date, n: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n)
type Status = 'pending' | 'overdue' | 'settled' | 'all'
const filters = reactive({ from: iso(addDays(new Date(), -7)), to: iso(addDays(new Date(), 30)), acquirerId: 0, status: 'pending' as Status })
const tabs = [
  { label: 'A receber', value: 'pending' },
  { label: 'Atrasados', value: 'overdue' },
  { label: 'Recebidos', value: 'settled' },
  { label: 'Todos', value: 'all' },
]

const { data: acquirers } = await useAsyncData('card-acquirers-all', async () => {
  const { data } = await api.GET('/card-acquirers', { params: { query: { includeInactive: true } } })
  return data?.items ?? []
})
const acquirerItems = computed(() => [
  { value: 0, label: 'Todas as maquininhas' },
  ...(acquirers.value ?? []).map(a => ({ value: a.id, label: a.name })),
])

const { data, refresh, pending } = await useAsyncData('card-settlements', async () => {
  const { data } = await api.GET('/card-settlements', {
    params: { query: { from: filters.from, to: filters.to, acquirerId: filters.acquirerId || undefined, status: filters.status } },
  })
  return data ?? null
}, { watch: [() => filters.from, () => filters.to, () => filters.acquirerId, () => filters.status] })
useLiveRefresh('receivables', refresh)

type Item = NonNullable<typeof data.value>['items'][number]
const items = computed(() => data.value?.items ?? [])
const totals = computed(() => data.value?.totals)
const groups = computed(() => (data.value?.days ?? []).map(d => ({ ...d, items: items.value.filter(i => i.expectedOn === d.date) })))

const brl = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const shortDate = (s: string) => formatDate(`${s}T12:00:00`)
const dayLabel = (s: string) => {
  const today = iso(new Date())
  const prefix = s === today ? 'Hoje · ' : s === iso(addDays(new Date(), 1)) ? 'Amanhã · ' : s === iso(addDays(new Date(), -1)) ? 'Ontem · ' : ''
  const text = new Date(`${s}T12:00:00`).toLocaleDateString('pt-BR', { weekday: 'long', day: '2-digit', month: '2-digit', year: 'numeric' })
  return prefix + text.charAt(0).toUpperCase() + text.slice(1)
}
const modalityText = (i: Item) => (i.modality === 'debit' ? 'Débito' : i.modality === 'pix' ? 'Pix' : i.installments > 1 ? `Crédito ${i.installments}x` : 'Crédito à vista')
const statusBadge = {
  pending: { label: 'A receber', color: 'neutral' as const },
  overdue: { label: 'Atrasado', color: 'error' as const },
  settled: { label: 'Recebido', color: 'success' as const },
  divergent: { label: 'Recebido com diferença', color: 'warning' as const },
}
function preset(days: number) {
  filters.from = iso(new Date())
  filters.to = iso(addDays(new Date(), days))
}

// --- Seleção ----------------------------------------------------------------------------------
const selected = ref(new Set<number>())
watch(items, (list) => {
  const open = new Set(list.filter(i => !i.settledOn).map(i => i.id))
  selected.value = new Set([...selected.value].filter(id => open.has(id)))
})
const toggle = (id: number, on: boolean) => {
  const s = new Set(selected.value)
  if (on) s.add(id)
  else s.delete(id)
  selected.value = s
}
const selectedItems = computed(() => items.value.filter(i => selected.value.has(i.id)))
const selectedTotal = computed(() => selectedItems.value.reduce((t, i) => t + Number(i.amount), 0))

// --- Marcar como recebido ----------------------------------------------------------------------
const settleOpen = ref(false)
const settleList = ref<Item[]>([])
const settleForm = reactive({ on: iso(new Date()), amount: null as number | null, notes: '' })
const settling = ref(false)
const settleError = ref('')
function startSettle(list: Item[]) {
  if (!list.length) return
  settleList.value = list
  // Todos previstos para o mesmo dia (até hoje): sugere esse dia; senão, hoje.
  const days = [...new Set(list.map(i => i.expectedOn))]
  const today = iso(new Date())
  settleForm.on = days.length === 1 && days[0]! <= today ? days[0]! : today
  settleForm.amount = list.length === 1 ? Number(list[0]!.amount) : null
  settleForm.notes = ''
  settleError.value = ''
  settleOpen.value = true
}
const settleExpected = computed(() => settleList.value.reduce((t, i) => t + Number(i.amount), 0))
const settleDiff = computed(() => (settleList.value.length === 1 && settleForm.amount != null ? settleForm.amount - settleExpected.value : 0))
async function confirmSettle() {
  settling.value = true
  settleError.value = ''
  const single = settleList.value.length === 1
  const { data: res, error } = await api.POST('/card-settlements/settle', {
    body: {
      settledOn: settleForm.on,
      notes: settleForm.notes.trim() || undefined,
      items: settleList.value.map(i => ({ id: i.id, amount: single && settleForm.amount != null ? settleForm.amount.toFixed(2) : undefined })),
    },
  })
  settling.value = false
  if (error) return void (settleError.value = apiErrorMessage(error))
  const n = res?.updated ?? 0
  toast.add({ title: n === 1 ? 'Repasse marcado como recebido' : `${n} repasses marcados como recebidos`, color: 'success' })
  settleOpen.value = false
  selected.value = new Set()
  await refresh()
}
async function unsettle(i: Item) {
  const { error } = await api.POST('/card-settlements/unsettle', { body: { ids: [i.id] } })
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  toast.add({ title: 'Marcação desfeita', color: 'success' })
  await refresh()
}
</script>

<template>
  <UDashboardPanel id="card-settlements">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <!-- Números do topo -->
        <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <button type="button" class="rounded-xl border border-default bg-default p-4 text-left transition hover:border-error" data-testid="total-overdue" @click="filters.status = 'overdue'">
            <p class="text-xs text-muted">
              Atrasados
            </p>
            <p class="text-lg font-bold" :class="Number(totals?.overdueTotal) ? 'text-error' : 'text-highlighted'">
              {{ brl(totals?.overdueTotal ?? 0) }}
            </p>
            <p class="text-xs text-muted">
              {{ totals?.overdueCount ?? 0 }} {{ totals?.overdueCount === 1 ? 'repasse' : 'repasses' }}
            </p>
          </button>
          <button type="button" class="rounded-xl border border-default bg-default p-4 text-left transition hover:border-primary" @click="filters.status = 'pending'">
            <p class="text-xs text-muted">
              A receber (de hoje em diante)
            </p>
            <p class="text-lg font-bold text-highlighted">
              {{ brl(totals?.upcomingTotal ?? 0) }}
            </p>
          </button>
          <div class="rounded-xl border border-default bg-default p-4">
            <p class="text-xs text-muted">
              Recebidos no período
            </p>
            <p class="text-lg font-bold text-highlighted">
              {{ brl(totals?.settledTotal ?? 0) }}
            </p>
          </div>
          <div class="rounded-xl border border-default bg-default p-4">
            <p class="text-xs text-muted">
              Diferenças no período
            </p>
            <p class="text-lg font-bold" :class="Number(totals?.differences) < 0 ? 'text-error' : Number(totals?.differences) > 0 ? 'text-warning' : 'text-highlighted'" data-testid="total-differences">
              {{ brl(totals?.differences ?? 0) }}
            </p>
          </div>
        </div>

        <UPageCard
          title="Cartões a receber"
          description="O que cada maquininha vai depositar, já sem a taxa. Confira com o extrato da credenciadora e marque o que caiu; a data pode cair no próximo dia útil."
        >
          <UTabs v-model="filters.status" :items="tabs" :content="false" size="sm" class="w-full sm:w-fit" data-testid="settlement-tabs" />
          <div class="flex flex-wrap items-end gap-3">
            <template v-if="filters.status !== 'overdue'">
              <UFormField label="Previsto de">
                <UInput v-model="filters.from" type="date" />
              </UFormField>
              <UFormField label="Até">
                <UInput v-model="filters.to" type="date" :min="filters.from" />
              </UFormField>
            </template>
            <UFormField label="Maquininha" class="min-w-48">
              <USelect v-model="filters.acquirerId" :items="acquirerItems" class="w-full" />
            </UFormField>
            <div v-if="filters.status !== 'overdue'" class="flex gap-1">
              <UButton label="7 dias" size="sm" color="neutral" variant="outline" @click="preset(7)" />
              <UButton label="30 dias" size="sm" color="neutral" variant="outline" @click="preset(30)" />
              <UButton label="90 dias" size="sm" color="neutral" variant="outline" @click="preset(90)" />
            </div>
          </div>
          <p v-if="filters.status === 'overdue'" class="text-sm text-muted">
            Todos os repasses que já deviam ter caído e não foram marcados (de qualquer data).
          </p>

          <div v-for="g in groups" :key="g.date" class="space-y-1" data-testid="settlement-day">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-default pb-1">
              <p class="text-sm font-semibold text-highlighted">
                {{ dayLabel(g.date) }}
              </p>
              <div class="flex items-center gap-2">
                <UButton
                  v-if="canSettle && g.items.some(i => !i.settledOn)"
                  label="Marcar o dia como recebido"
                  size="xs"
                  color="neutral"
                  variant="outline"
                  icon="i-lucide-check-check"
                  data-testid="settle-day"
                  @click="startSettle(g.items.filter(i => !i.settledOn))"
                />
                <p class="text-sm font-semibold text-highlighted">
                  {{ brl(g.total) }}
                </p>
              </div>
            </div>
            <ul class="divide-y divide-default text-sm">
              <li v-for="i in g.items" :key="i.id" class="flex flex-wrap items-start gap-x-3 gap-y-1 py-2" data-testid="settlement-item">
                <UCheckbox
                  v-if="canSettle"
                  :model-value="selected.has(i.id)"
                  :disabled="!!i.settledOn"
                  :aria-label="`Selecionar o repasse da venda ${i.saleNumber}`"
                  class="pt-0.5"
                  @update:model-value="v => toggle(i.id, !!v)"
                />
                <div class="min-w-0 flex-1">
                  <p class="flex flex-wrap items-center gap-2">
                    <span class="text-default">{{ i.acquirerName }} · {{ modalityText(i) }}<template v-if="i.installments > 1"> · parcela {{ i.number }}/{{ i.installments }}</template></span>
                    <UBadge :label="statusBadge[i.status].label" :color="statusBadge[i.status].color" variant="subtle" size="sm" />
                  </p>
                  <p class="text-xs text-muted">
                    <ULink :to="`/app/sales?venda=${i.saleId}`" class="text-primary">venda nº {{ i.saleNumber }}</ULink>
                    <template v-if="i.customerName"> · {{ i.customerName }}</template>
                    · recebido {{ shortDate(i.receivedOn) }}
                    <template v-if="i.authorization"> · NSU {{ i.authorization }}</template>
                  </p>
                  <p v-if="i.settledOn" class="text-xs text-muted">
                    Caiu {{ shortDate(i.settledOn) }}<span v-if="i.status === 'divergent'">: <strong :class="Number(i.difference) < 0 ? 'text-error' : 'text-warning'">{{ brl(i.settledAmount!) }} ({{ Number(i.difference) > 0 ? '+' : '' }}{{ brl(i.difference!) }})</strong></span>
                    · marcado por {{ i.settledBy ?? 'Sistema' }}<template v-if="i.settleNotes"> · {{ i.settleNotes }}</template>
                    <ULink v-if="canSettle" class="ml-1 text-primary" data-testid="unsettle" @click="unsettle(i)">desfazer</ULink>
                  </p>
                </div>
                <div class="flex items-center gap-2">
                  <span class="font-medium text-highlighted">{{ brl(i.amount) }}</span>
                  <UButton v-if="canSettle && !i.settledOn" label="Caiu" size="xs" icon="i-lucide-check" color="success" variant="soft" data-testid="settle-one" @click="startSettle([i])" />
                </div>
              </li>
            </ul>
          </div>
          <p v-if="!pending && !groups.length" class="py-6 text-center text-sm text-muted">
            {{ filters.status === 'overdue' ? 'Nenhum repasse atrasado.' : 'Nenhum repasse nesse período.' }}
          </p>
        </UPageCard>
      </div>

      <!-- Barra da seleção -->
      <div
        v-if="selected.size"
        class="fixed inset-x-4 bottom-4 z-40 mx-auto flex max-w-xl flex-wrap items-center justify-between gap-3 rounded-xl bg-inverted px-4 py-3 text-sm text-inverted shadow-lg"
        data-testid="selection-bar"
      >
        <span>{{ selected.size }} {{ selected.size === 1 ? 'selecionado' : 'selecionados' }} · {{ brl(selectedTotal) }}</span>
        <div class="flex gap-2">
          <UButton label="Limpar" size="sm" color="neutral" variant="ghost" class="text-inverted" @click="selected = new Set()" />
          <UButton label="Marcar como recebidos" size="sm" icon="i-lucide-check-check" color="success" data-testid="settle-selected" @click="startSettle(selectedItems)" />
        </div>
      </div>

      <UModal v-model:open="settleOpen" :title="settleList.length === 1 ? 'Caiu na conta' : `Marcar ${settleList.length} repasses como recebidos`">
        <template #body>
          <div class="space-y-4">
            <p class="text-sm text-muted">
              Previsto: <strong class="text-highlighted">{{ brl(settleExpected) }}</strong>
              <template v-if="settleList.length > 1">
                ({{ settleList.length }} repasses; cada um conta como o valor previsto)
              </template>
            </p>
            <div class="grid gap-4 sm:grid-cols-2">
              <UFormField label="Dia que caiu na conta">
                <UInput v-model="settleForm.on" type="date" :max="iso(new Date())" class="w-full" data-testid="settle-date" />
              </UFormField>
              <UFormField v-if="settleList.length === 1" label="Valor que caiu" :help="settleDiff ? `Diferença de ${brl(settleDiff)}` : 'Igual ao previsto'">
                <MoneyInput v-model="settleForm.amount" aria-label="Valor que caiu" data-testid="settle-amount" />
              </UFormField>
            </div>
            <UFormField label="Observações">
              <UInput v-model="settleForm.notes" maxlength="300" class="w-full" :placeholder="settleDiff ? 'Ex.: tarifa de antecipação, chargeback' : undefined" />
            </UFormField>
            <UAlert v-if="settleError" color="error" variant="subtle" :title="settleError" />
          </div>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="settleOpen = false" />
            <UButton label="Confirmar" icon="i-lucide-check" :loading="settling" data-testid="settle-confirm" @click="confirmSettle" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
