<script setup lang="ts">
import type { Check, CheckDetail, CheckStatusTotal, CompanyAccountOption } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'checks.view' })
useHead({ title: 'Cheques · CEASA Fruit' })

// Cheques recebidos (a carteira) e emitidos pela empresa (api/internal/check).
// O topo mostra quanto há em cada situação; clicar num cartão filtra a lista.

const api = useApi()
const auth = useAuthStore()
const route = useRoute()
const canEdit = computed(() => auth.can('checks.edit'))

const direction = ref<'received' | 'issued'>('received')
const status = ref<Check['status'] | undefined>(undefined)
const search = ref('')
const debouncedSearch = ref('')
const goodForTo = ref('')
let searchTimer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => { debouncedSearch.value = v.trim() }, 250)
})
onScopeDispose(() => clearTimeout(searchTimer))
watch(direction, () => { status.value = undefined })

const { data, refresh, pending } = await useAsyncData('checks', async () => {
  const { data } = await api.GET('/checks', {
    params: {
      query: {
        direction: direction.value,
        status: status.value,
        search: debouncedSearch.value || undefined,
        goodForTo: goodForTo.value || undefined,
        pageSize: 100,
      },
    },
  })
  return data ?? { items: [], total: 0, totals: [] }
}, { watch: [direction, status, debouncedSearch, goodForTo] })
useLiveRefresh('checks', refresh)

const items = computed(() => (data.value?.items ?? []) as Check[])
const totals = computed(() => (data.value?.totals ?? []) as CheckStatusTotal[])

// Cartões do topo: as situações que pedem atenção, nesta ordem.
const cards = computed(() => {
  const order = direction.value === 'received'
    ? ['in_hand', 'deposited', 'returned', 'passed_on', 'cleared'] as const
    : ['issued', 'returned', 'cleared'] as const
  return order.map((s) => {
    const t = totals.value.find(x => x.status === s)
    return { status: s, quantity: t?.quantity ?? 0, total: t?.total ?? '0.00' }
  })
})

const { data: accountsData } = await useAsyncData('check-company-accounts', async () => {
  const { data } = await api.GET('/checks/company-accounts')
  return (data?.items ?? []) as CompanyAccountOption[]
})
const accounts = computed(() => accountsData.value ?? [])

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const date = (s: string) => formatDate(`${s}T12:00:00`)
const todayISO = new Date().toLocaleDateString('sv-SE')
const statusColor: Record<string, 'neutral' | 'primary' | 'success' | 'warning' | 'error' | 'info'> = {
  in_hand: 'primary', deposited: 'info', cleared: 'success', returned: 'error',
  passed_on: 'warning', redeemed: 'neutral', cancelled: 'neutral', issued: 'primary',
}

// "A depositar até hoje": em carteira com o bom para vencido ou de hoje.
function dueToday() {
  status.value = direction.value === 'received' ? 'in_hand' : 'issued'
  goodForTo.value = todayISO
}
function clearFilters() {
  status.value = undefined
  goodForTo.value = ''
  search.value = ''
}

// --- Detalhe e formulário ----------------------------------------------------------------
const detailOpen = ref(false)
const detailId = ref<number | null>(null)
function openDetail(id: number) {
  detailId.value = id
  detailOpen.value = true
}
// Link do histórico de alterações: /app/finance/checks?cheque=12
onMounted(() => {
  const id = Number(route.query.cheque)
  if (id) openDetail(id)
})

const formOpen = ref(false)
const editing = ref<CheckDetail | null>(null)
function startNew() {
  editing.value = null
  formOpen.value = true
}
function startEdit(c: CheckDetail) {
  editing.value = c
  detailOpen.value = false
  formOpen.value = true
}
function saved(c: CheckDetail) {
  refresh()
  openDetail(c.id)
}
</script>

<template>
  <UDashboardPanel id="checks">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="canEdit" :label="direction === 'received' ? 'Cheque recebido' : 'Cheque emitido'" icon="i-lucide-plus" @click="startNew" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-6xl space-y-5">
        <UTabs
          v-model="direction"
          :items="[{ label: 'Recebidos (carteira)', value: 'received' }, { label: 'Emitidos pela empresa', value: 'issued' }]"
          :content="false"
          class="w-full sm:w-fit"
        />

        <!-- Totais por situação -->
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
          <button
            v-for="c in cards"
            :key="c.status"
            type="button"
            class="rounded-xl border p-3 text-left transition hover:bg-elevated/60"
            :class="status === c.status ? 'border-primary bg-accent-soft/40' : 'border-default bg-default'"
            :data-testid="`total-${c.status}`"
            @click="status = status === c.status ? undefined : c.status"
          >
            <p class="text-xs font-medium text-muted">
              {{ checkStatusLabels[c.status] }} · {{ c.quantity }}
            </p>
            <p class="text-lg font-bold text-highlighted">
              {{ money(c.total) }}
            </p>
          </button>
        </div>

        <UPageCard>
          <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
            <UInput v-model="search" icon="i-lucide-search" placeholder="Número, emitente ou cliente" class="w-full sm:max-w-xs" :loading="pending" />
            <UButton label="Bom para até hoje" icon="i-lucide-calendar-check" color="neutral" variant="outline" @click="dueToday" />
            <UButton v-if="status || goodForTo || search" label="Limpar filtros" color="neutral" variant="ghost" @click="clearFilters" />
          </div>

          <ul v-if="items.length" class="mt-3 divide-y divide-default">
            <li v-for="c in items" :key="c.id">
              <button
                type="button"
                class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40"
                data-testid="check-row"
                @click="openDetail(c.id)"
              >
                <div class="w-24 shrink-0">
                  <p class="text-sm font-medium" :class="c.goodFor <= todayISO && (c.status === 'in_hand' || c.status === 'issued') ? 'text-warning' : 'text-highlighted'">
                    {{ date(c.goodFor) }}
                  </p>
                  <p class="text-xs text-muted">
                    bom para
                  </p>
                </div>
                <div class="min-w-0 flex-1">
                  <p class="truncate font-medium text-highlighted">
                    {{ c.issuerName }}
                  </p>
                  <p class="truncate text-xs text-muted">
                    nº {{ c.number }} · {{ c.bank.code ?? '' }} {{ c.bank.shortName }}<template v-if="c.party">
                      · {{ c.party.name }}
                    </template>
                  </p>
                </div>
                <div class="flex items-center gap-3">
                  <UBadge :label="checkStatusLabels[c.status]" :color="statusColor[c.status]" variant="subtle" />
                  <span class="w-28 text-right font-semibold text-highlighted">{{ money(c.amount) }}</span>
                </div>
              </button>
            </li>
          </ul>
          <p v-else-if="!pending" class="mt-6 text-center text-sm text-muted">
            Nenhum cheque.
          </p>
        </UPageCard>
      </div>

      <ChecksCheckDetailPanel v-model:open="detailOpen" :check-id="detailId" :accounts="accounts" :can-edit="canEdit" @edit="startEdit" />
      <ChecksCheckForm v-model:open="formOpen" :direction="editing?.direction ?? direction" :check="editing" :accounts="accounts" @saved="saved" />
    </template>
  </UDashboardPanel>
</template>
