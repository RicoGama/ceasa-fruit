<script setup lang="ts">
import type { Sale } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Vendas e pedidos · CEASA Fruit' })

// Vendas e pedidos (api/internal/sale). Os botões do topo filtram pela
// situação; clicar numa venda abre o detalhe com as ações.

const api = useApi()
const auth = useAuthStore()
const route = useRoute()
const canEdit = computed(() => auth.can('sales.edit'))

const status = ref<Sale['status'] | undefined>(undefined)
// Box: abre no atual; 0 = todos os boxes.
const boxes = useUnits()
const unitFilter = ref<number>(boxes.current.value ?? 0)
watch(boxes.current, (v) => { unitFilter.value = v ?? 0 })
const unitQuery = computed(() => boxes.multi.value && unitFilter.value ? unitFilter.value : undefined)
const search = ref('')
const debouncedSearch = ref('')
const soldFrom = ref('')
const soldTo = ref('')
let searchTimer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => { debouncedSearch.value = v.trim() }, 250)
})
onScopeDispose(() => clearTimeout(searchTimer))

const { data, refresh, pending } = await useAsyncData('sales', async () => {
  const { data } = await api.GET('/sales', {
    params: {
      query: {
        status: status.value,
        search: debouncedSearch.value || undefined,
        soldFrom: soldFrom.value || undefined,
        soldTo: soldTo.value || undefined,
        unitId: unitQuery.value,
        pageSize: 100,
      },
    },
  })
  return data ?? { items: [], total: 0, sum: '0.00' }
}, { watch: [status, debouncedSearch, soldFrom, soldTo, unitQuery] })
useLiveRefresh('sales', refresh)

const items = computed(() => (data.value?.items ?? []) as Sale[])
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const statusTabs = [
  { label: 'Todas', value: 'all' },
  ...Object.entries(saleStatusLabels).map(([value, label]) => ({ label, value })),
]
const statusTab = computed({
  get: () => status.value ?? 'all',
  set: (v: string) => { status.value = v === 'all' ? undefined : v as Sale['status'] },
})
function onlyToday() {
  const t = new Date().toLocaleDateString('sv-SE')
  soldFrom.value = t
  soldTo.value = t
}
function clearFilters() {
  status.value = undefined
  search.value = ''
  soldFrom.value = ''
  soldTo.value = ''
}

// --- Detalhe ----------------------------------------------------------------------------
const detailOpen = ref(false)
const detailId = ref<number | null>(null)
function openDetail(id: number) {
  detailId.value = id
  detailOpen.value = true
}
// /app/sales?venda=12 (depois de salvar, ou pelo histórico de alterações)
onMounted(() => {
  const id = Number(route.query.venda)
  if (id) openDetail(id)
})
</script>

<template>
  <UDashboardPanel id="sales">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="canEdit" label="Nova venda" icon="i-lucide-plus" to="/app/sales/new" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-6xl space-y-5">
        <UTabs v-model="statusTab" :items="statusTabs" :content="false" class="w-full overflow-x-auto sm:w-fit" />

        <UPageCard>
          <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <USelect v-if="boxes.multi.value" v-model="unitFilter" :items="boxes.items(true)" class="w-full sm:w-44" aria-label="Box" data-testid="sales-unit" />
            <UInput v-model="search" icon="i-lucide-search" placeholder="Número ou cliente" class="w-full sm:max-w-xs" :loading="pending" />
            <div class="flex items-center gap-2">
              <UInput v-model="soldFrom" type="date" class="w-full sm:w-40" aria-label="De" />
              <span class="text-sm text-muted">até</span>
              <UInput v-model="soldTo" type="date" class="w-full sm:w-40" aria-label="Até" />
            </div>
            <UButton label="Hoje" icon="i-lucide-calendar-check" color="neutral" variant="outline" @click="onlyToday" />
            <UButton v-if="status || search || soldFrom || soldTo" label="Limpar filtros" color="neutral" variant="ghost" @click="clearFilters" />
          </div>

          <p v-if="data?.total" class="mt-3 text-sm text-muted" data-testid="sales-sum">
            {{ data.total }} {{ data.total === 1 ? 'venda' : 'vendas' }} · {{ money(data.sum) }} <span class="text-xs">(sem as canceladas)</span>
          </p>

          <ul v-if="items.length" class="mt-2 divide-y divide-default">
            <li v-for="v in items" :key="v.id">
              <button
                type="button"
                class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40"
                data-testid="sale-row"
                @click="openDetail(v.id)"
              >
                <div class="w-20 shrink-0">
                  <p class="text-sm font-semibold text-highlighted">
                    nº {{ v.number }}
                  </p>
                  <p class="text-xs text-muted">
                    {{ formatDate(v.soldAt) }}
                  </p>
                </div>
                <div class="min-w-0 flex-1">
                  <p class="truncate font-medium text-highlighted">
                    {{ v.customer?.name ?? 'Consumidor no balcão' }}
                  </p>
                  <p class="truncate text-xs text-muted">
                    <template v-if="boxes.multi.value && !unitQuery">{{ v.unitName }} · </template>{{ saleChannelLabels[v.channel] }} · {{ v.items }} {{ v.items === 1 ? 'item' : 'itens' }} · {{ deliveryModeLabels[v.deliveryMode] }} {{ v.deliveryDate ? formatDate(`${v.deliveryDate}T12:00:00`) : '' }}
                  </p>
                </div>
                <div class="flex items-center gap-3">
                  <UBadge :label="saleStatusLabels[v.status]" :color="saleStatusColors[v.status]" variant="subtle" />
                  <span class="w-28 text-right font-semibold" :class="v.status === 'cancelled' ? 'text-muted line-through' : 'text-highlighted'">{{ money(v.total) }}</span>
                </div>
              </button>
            </li>
          </ul>
          <p v-else-if="!pending" class="mt-6 text-center text-sm text-muted">
            Nenhuma venda.
          </p>
        </UPageCard>
      </div>

      <SalesSaleDetailPanel v-model:open="detailOpen" :sale-id="detailId" :can-edit="canEdit" />
    </template>
  </UDashboardPanel>
</template>
