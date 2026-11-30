<script setup lang="ts">
import type { Receivable, ReceivableTotals } from '~/types'
import type { InstallmentToReceive } from '~/components/finance/ReceiveDialog.vue'

definePageMeta({ layout: 'dashboard', permission: 'receivables.view' })
useHead({ title: 'Contas a receber · CEASA Fruit' })

// As parcelas das vendas (api/internal/receivable). O topo mostra quanto
// falta receber; clicar num cartão filtra. Receber abre a janela de
// recebimento; o nº da venda abre a venda.

const api = useApi()
const auth = useAuthStore()
const canReceive = computed(() => auth.can('receivables.edit') || auth.can('cash.operate'))

type State = 'open' | 'overdue' | 'paid' | 'all'
const state = ref<State>('open')
const search = ref('')
const debounced = ref('')
const dueFrom = ref('')
const dueTo = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(timer)
  timer = setTimeout(() => { debounced.value = v.trim() }, 250)
})
onScopeDispose(() => clearTimeout(timer))

const { data, refresh, pending } = await useAsyncData('receivables', async () => {
  const { data } = await api.GET('/receivables', {
    params: { query: { state: state.value, search: debounced.value || undefined, dueFrom: dueFrom.value || undefined, dueTo: dueTo.value || undefined, pageSize: 100 } },
  })
  return data ?? { items: [], total: 0, totals: { overdue: '0.00', dueToday: '0.00', next7Days: '0.00', openTotal: '0.00' } }
}, { watch: [state, debounced, dueFrom, dueTo] })
useLiveRefresh('receivables', refresh)

const items = computed(() => (data.value?.items ?? []) as Receivable[])
const totals = computed(() => data.value?.totals as ReceivableTotals | undefined)
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const date = (s: string) => formatDate(`${s}T12:00:00`)
const todayISO = new Date().toLocaleDateString('sv-SE')
const plus7 = new Date(Date.now() + 7 * 864e5).toLocaleDateString('sv-SE')

const cards = computed(() => [
  { key: 'overdue', label: 'Vencido', value: totals.value?.overdue ?? '0.00', color: 'text-error', apply: () => setFilter('overdue') },
  { key: 'today', label: 'Vence hoje', value: totals.value?.dueToday ?? '0.00', color: 'text-warning', apply: () => setFilter('open', todayISO, todayISO) },
  { key: 'week', label: 'Próximos 7 dias', value: totals.value?.next7Days ?? '0.00', color: 'text-highlighted', apply: () => setFilter('open', '', plus7) },
  { key: 'open', label: 'Total em aberto', value: totals.value?.openTotal ?? '0.00', color: 'text-highlighted', apply: () => setFilter('open') },
])
const activeCard = ref('open')
function setFilter(s: State, from = '', to = '') {
  state.value = s
  dueFrom.value = from
  dueTo.value = to
}
function pick(c: { key: string, apply: () => void }) {
  activeCard.value = c.key
  c.apply()
}

// --- Receber ----------------------------------------------------------------------------
const receiveOpen = ref(false)
const toReceive = ref<InstallmentToReceive | null>(null)
function startReceive(r: Receivable) {
  toReceive.value = {
    id: r.id, saleNumber: r.saleNumber, number: r.number, installments: r.installments,
    remaining: r.remaining, method: r.method, customerName: r.customer?.name,
  }
  receiveOpen.value = true
}

// --- Venda -------------------------------------------------------------------------------
const saleOpen = ref(false)
const saleId = ref<number | null>(null)
function openSale(id: number) {
  saleId.value = id
  saleOpen.value = true
}
</script>

<template>
  <UDashboardPanel id="receivables">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-6xl space-y-5">
        <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <button
            v-for="c in cards"
            :key="c.key"
            type="button"
            class="rounded-xl border p-3 text-left transition hover:bg-elevated/60"
            :class="activeCard === c.key ? 'border-primary bg-accent-soft/40' : 'border-default bg-default'"
            :data-testid="`receivable-total-${c.key}`"
            @click="pick(c)"
          >
            <p class="text-xs font-medium text-muted">
              {{ c.label }}
            </p>
            <p class="text-lg font-bold" :class="c.color">
              {{ money(c.value) }}
            </p>
          </button>
        </div>

        <UPageCard>
          <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <UTabs
              v-model="state"
              :items="[{ label: 'Em aberto', value: 'open' }, { label: 'Vencidas', value: 'overdue' }, { label: 'Quitadas', value: 'paid' }, { label: 'Todas', value: 'all' }]"
              :content="false"
              size="sm"
              class="w-full overflow-x-auto sm:w-fit"
              @update:model-value="activeCard = ''"
            />
            <UInput v-model="search" icon="i-lucide-search" placeholder="Nº da venda ou cliente" class="w-full sm:max-w-xs" :loading="pending" />
            <UButton v-if="dueFrom || dueTo || search" label="Limpar filtros" color="neutral" variant="ghost" @click="setFilter(state); search = ''" />
          </div>

          <ul v-if="items.length" class="mt-3 divide-y divide-default">
            <li v-for="r in items" :key="r.id" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-3" data-testid="receivable-row">
              <div class="w-24 shrink-0">
                <p class="text-sm font-medium" :class="r.state === 'overdue' ? 'text-error' : 'text-highlighted'">
                  {{ date(r.dueDate) }}
                </p>
                <p class="text-xs text-muted">
                  vencimento
                </p>
              </div>
              <div class="min-w-0 flex-1">
                <p class="truncate font-medium text-highlighted">
                  {{ r.customer?.name ?? 'Consumidor no balcão' }}
                </p>
                <p class="truncate text-xs text-muted">
                  <button type="button" class="underline-offset-2 hover:underline" @click="openSale(r.saleId)">
                    venda nº {{ r.saleNumber }}
                  </button>
                  · {{ r.installments > 1 ? `parcela ${r.number}/${r.installments}` : 'parcela única' }} · {{ paymentMethodLabels[r.method] }}
                  <template v-if="Number(r.paidAmount) && !r.paidAt">
                    · pago {{ money(r.paidAmount) }}
                  </template>
                </p>
              </div>
              <div class="flex items-center gap-3">
                <UBadge :label="receivableStateLabels[r.state]" :color="receivableStateColors[r.state]" variant="subtle" />
                <span class="w-28 text-right font-semibold text-highlighted">{{ money(r.paidAt ? r.amount : r.remaining) }}</span>
                <UButton v-if="canReceive && !r.paidAt" label="Receber" size="sm" icon="i-lucide-hand-coins" data-testid="receivable-receive" @click="startReceive(r)" />
              </div>
            </li>
          </ul>
          <p v-else-if="!pending" class="mt-6 text-center text-sm text-muted">
            Nenhuma parcela.
          </p>
        </UPageCard>
      </div>

      <FinanceReceiveDialog v-model:open="receiveOpen" :installment="toReceive" @received="refresh()" />
      <SalesSaleDetailPanel v-model:open="saleOpen" :sale-id="saleId" :can-edit="auth.can('sales.edit')" />
    </template>
  </UDashboardPanel>
</template>
