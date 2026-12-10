<script setup lang="ts">
import type { StockTransferSummary } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock.view' })
useHead({ title: 'Transferências entre boxes · CEASA Fruit' })

// Transferências entre boxes. Abre no box atual (as que saem e as que chegam)
// e na aba "Em trânsito": é ali que quem está no destino confere a chegada.

const api = useApi()
const auth = useAuthStore()
const route = useRoute()
const boxes = useUnits()

const status = ref<'in_transit' | 'received' | 'cancelled' | ''>('in_transit')
const unitFilter = ref<number>(boxes.current.value ?? 0)
watch(boxes.current, (v) => { unitFilter.value = v ?? 0 })
const unitQuery = computed(() => unitFilter.value || undefined)

const { data, refresh, pending } = await useAsyncData('stock-transfers', async () => {
  const { data } = await api.GET('/stock/transfers', { params: { query: { status: status.value || undefined, unitId: unitQuery.value } } })
  return { items: (data?.items ?? []) as StockTransferSummary[], arriving: data?.arriving ?? 0 }
}, { watch: [status, unitQuery] })
useLiveRefresh('stock', refresh)

const tabs = computed(() => [
  { label: 'Em trânsito', value: 'in_transit', badge: data.value?.arriving ? { label: String(data.value.arriving), color: 'warning' as const, variant: 'solid' as const } : undefined },
  { label: 'Recebidas', value: 'received' },
  { label: 'Canceladas', value: 'cancelled' },
  { label: 'Todas', value: '' },
])
// Direção vista do box filtrado.
function direction(t: StockTransferSummary) {
  if (!unitQuery.value) return null
  return t.toUnit.id === unitQuery.value ? 'chegando' : 'saindo'
}
const when = (s: string) => new Date(s).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })

const panelOpen = ref(false)
const transferId = ref<number | null>(null)
function openTransfer(id: number) {
  transferId.value = id
  panelOpen.value = true
}
onMounted(() => {
  const id = Number(route.query.t)
  if (id) openTransfer(id)
})
</script>

<template>
  <UDashboardPanel id="stock-transfers">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="auth.can('stock.edit')" label="Nova transferência" icon="i-lucide-truck" to="/app/stock/transfers/new" data-testid="transfer-new" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-5">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
          <UTabs v-model="status" :items="tabs" :content="false" class="w-full overflow-x-auto sm:w-fit" />
          <USelect v-if="boxes.multi.value" v-model="unitFilter" :items="boxes.items(true)" class="w-full sm:ml-auto sm:w-52" aria-label="Box" data-testid="transfers-unit" />
        </div>
        <UPageCard>
          <ul v-if="data?.items.length" class="divide-y divide-default">
            <li v-for="t in data.items" :key="t.id">
              <button type="button" class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40" data-testid="transfer-row" @click="openTransfer(t.id)">
                <div class="w-24 shrink-0">
                  <p class="font-semibold text-highlighted">
                    {{ t.code }}
                  </p>
                  <p class="text-xs text-muted">
                    {{ when(t.createdAt) }}
                  </p>
                </div>
                <div class="min-w-0 flex-1">
                  <p class="flex flex-wrap items-center gap-1.5 font-medium text-highlighted">
                    {{ t.fromUnit.name }} <UIcon name="i-lucide-arrow-right" class="size-4 text-muted" /> {{ t.toUnit.name }}
                    <UBadge v-if="direction(t)" :label="direction(t)!" :color="direction(t) === 'chegando' ? 'info' : 'neutral'" variant="outline" size="sm" />
                  </p>
                  <p class="truncate text-xs text-muted">
                    {{ t.products }} · {{ t.items }} {{ t.items === 1 ? 'lote' : 'lotes' }}<template v-if="t.createdBy">
                      · {{ t.createdBy }}
                    </template>
                  </p>
                </div>
                <UBadge :label="transferStatusLabels[t.status]" :color="transferStatusColors[t.status]" variant="subtle" />
              </button>
            </li>
          </ul>
          <p v-else-if="!pending" class="py-6 text-center text-sm text-muted">
            {{ status === 'in_transit' ? 'Nenhuma mercadoria em trânsito.' : 'Nenhuma transferência.' }}
          </p>
        </UPageCard>
      </div>
      <StockTransferPanel v-model:open="panelOpen" :transfer-id="transferId" />
    </template>
  </UDashboardPanel>
</template>
