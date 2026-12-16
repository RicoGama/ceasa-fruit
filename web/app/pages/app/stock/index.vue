<script setup lang="ts">
import type { HeldLot, Lot, ProductStock } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock.view' })
useHead({ title: 'Estoque por lote · CEASA Fruit' })

// Estoque por lote (api/internal/stock). "Por produto": quanto tem de cada um
// e o lote mais antigo. "Lotes": cada pilha, com a cor do dia, o local e a
// validade. Ler a etiqueta (L123) abre o lote. Com mais de um box, abre no
// box atual (topo do menu) e dá para ver outro ou todos somados.

const api = useApi()
const auth = useAuthStore()
const route = useRoute()
const toast = useToast()

const tab = ref<'products' | 'lots' | 'held'>(useRoute().query.aba === 'avaliacao' ? 'held' : 'products')
const search = ref('')
const debounced = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(timer)
  timer = setTimeout(() => { debounced.value = v.trim() }, 250)
})
onScopeDispose(() => clearTimeout(timer))
const boxes = useUnits()
// 0 = todos os boxes somados.
const unitFilter = ref<number>(boxes.current.value ?? 0)
watch(boxes.current, (v) => { unitFilter.value = v ?? 0 })
const unitQuery = computed(() => boxes.multi.value && unitFilter.value ? unitFilter.value : undefined)
const productId = ref<number | undefined>(undefined)
const locationId = ref<number | undefined>(undefined)
const showEmpty = ref(false)

const { data: products, refresh: refreshProducts, pending: pendingProducts } = await useAsyncData('stock-products', async () => {
  const { data } = await api.GET('/stock/products', { params: { query: { search: tab.value === 'products' ? debounced.value || undefined : undefined, unitId: unitQuery.value } } })
  return (data?.items ?? []) as ProductStock[]
}, { watch: [debounced, tab, unitQuery] })
const { data: lots, refresh: refreshLots, pending: pendingLots } = await useAsyncData('stock-lots', async () => {
  const { data } = await api.GET('/stock/lots', {
    params: { query: { search: tab.value === 'lots' ? debounced.value || undefined : undefined, productId: productId.value, locationId: locationId.value, all: showEmpty.value, unitId: unitQuery.value } },
  })
  return (data?.items ?? []) as Lot[]
}, { watch: [debounced, productId, locationId, showEmpty, tab, unitQuery] })
// Em avaliação: lotes fora da venda até alguém liberar (a fila de quem avalia).
const { data: held, refresh: refreshHeld } = await useAsyncData('stock-held', async () => {
  const { data } = await api.GET('/stock/held', { params: { query: { unitId: unitQuery.value } } })
  return (data?.items ?? []) as HeldLot[]
}, { watch: [unitQuery] })
useLiveRefresh('stock', async () => { await Promise.all([refreshProducts(), refreshLots(), refreshHeld()]) })
const tabItems = computed(() => [
  { label: 'Por produto', value: 'products' },
  { label: 'Lotes', value: 'lots' },
  { label: held.value?.length ? `Em avaliação (${held.value.length})` : 'Em avaliação', value: 'held' },
])

const { data: locations } = await useAsyncData('stock-locations-active', async () => {
  const { data } = await api.GET('/stock-locations')
  return (data?.items ?? []).filter(l => l.active)
})
const locationItems = computed(() => [{ value: undefined, label: 'Todos os locais' }, ...(locations.value ?? [])
  .filter(l => !unitQuery.value || l.unitId === unitQuery.value)
  .map(l => ({ value: l.id as number | undefined, label: boxes.multi.value && !unitQuery.value ? `${l.name} (${boxes.name(l.unitId)})` : l.name }))])
watch(unitQuery, () => { locationId.value = undefined })

// Alertas: lotes vencidos ou que vencem hoje/amanhã.
const alerts = computed(() => {
  const all = (lots.value ?? []).filter(l => Number(l.balance) > 0)
  return { expired: all.filter(l => l.state === 'expired').length, critical: all.filter(l => l.state === 'critical').length, attention: all.filter(l => l.state === 'attention').length }
})

const unit = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const qty = (s: string, u: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${unit(u)}`
const date = (s: string) => formatDate(`${s}T12:00:00`)

function showLots(p: ProductStock) {
  productId.value = p.product.id
  search.value = ''
  tab.value = 'lots'
}
function clearFilters() {
  productId.value = undefined
  locationId.value = undefined
  search.value = ''
  showEmpty.value = false
}
const filteredProduct = computed(() => productId.value ? (products.value ?? []).find(p => p.product.id === productId.value)?.product.name : null)

// --- Lote: abrir pelo clique ou pela leitura da etiqueta -------------------------------------
const detailOpen = ref(false)
const detailId = ref<number | null>(null)
function openLot(id: number) {
  detailId.value = id
  detailOpen.value = true
}
const scan = ref('')
async function readLabel() {
  const code = scan.value.trim().toUpperCase()
  const id = Number(code.replace(/^L/, ''))
  scan.value = ''
  if (!id) return
  const { data, error } = await api.GET('/stock/lots/{id}', { params: { path: { id } } })
  if (error || !data) return void toast.add({ title: `Lote ${code} não encontrado`, color: 'error' })
  openLot(data.id)
}
onMounted(() => {
  const id = Number(route.query.lote)
  if (id) openLot(id)
})
</script>

<template>
  <UDashboardPanel id="stock">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="auth.can('stock.edit')" label="Entrada" icon="i-lucide-package-plus" to="/app/stock/entries/new" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-6xl space-y-5">
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-4 sm:gap-3">
          <div class="rounded-xl border border-default bg-default p-3" data-testid="alert-expired">
            <p class="text-xs text-muted">
              Vencidos
            </p>
            <p class="text-base font-bold sm:text-lg" :class="alerts.expired ? 'text-error' : 'text-highlighted'">
              {{ alerts.expired }} {{ alerts.expired === 1 ? 'lote' : 'lotes' }}
            </p>
          </div>
          <div class="rounded-xl border border-default bg-default p-3" data-testid="alert-critical">
            <p class="text-xs text-muted">
              Vencem até amanhã
            </p>
            <p class="text-base font-bold sm:text-lg" :class="alerts.critical ? 'text-error' : 'text-highlighted'">
              {{ alerts.critical }} {{ alerts.critical === 1 ? 'lote' : 'lotes' }}
            </p>
          </div>
          <div class="rounded-xl border border-default bg-default p-3">
            <p class="text-xs text-muted">
              Vencem em até 7 dias
            </p>
            <p class="text-base font-bold sm:text-lg" :class="alerts.attention ? 'text-warning' : 'text-highlighted'">
              {{ alerts.attention }} {{ alerts.attention === 1 ? 'lote' : 'lotes' }}
            </p>
          </div>
          <button type="button" class="rounded-xl border border-default bg-default p-3 text-left hover:bg-elevated/40" data-testid="alert-held" @click="tab = 'held'">
            <p class="text-xs text-muted">
              Em avaliação
            </p>
            <p class="text-base font-bold sm:text-lg" :class="held?.length ? 'text-warning' : 'text-highlighted'">
              {{ held?.length ?? 0 }} {{ held?.length === 1 ? 'lote' : 'lotes' }}
            </p>
          </button>
        </div>

        <UPageCard>
          <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <UTabs v-model="tab" :items="tabItems" :content="false" size="sm" class="w-full sm:w-fit" />
            <USelect v-if="boxes.multi.value" v-model="unitFilter" :items="boxes.items(true)" class="w-full sm:w-44" aria-label="Box" data-testid="stock-unit" />
            <UInput v-if="tab !== 'held'" v-model="search" icon="i-lucide-search" :placeholder="tab === 'products' ? 'Buscar produto' : 'Código, produto ou fornecedor'" class="w-full sm:max-w-xs" :loading="pendingProducts || pendingLots" />
            <form class="w-full sm:w-44" @submit.prevent="readLabel">
              <UInput v-model="scan" icon="i-lucide-scan-line" placeholder="Ler etiqueta (L123)" class="w-full" aria-label="Ler etiqueta" data-testid="scan-lot" />
            </form>
            <template v-if="tab === 'lots'">
              <USelect v-model="locationId" :items="locationItems" class="w-full sm:w-44" aria-label="Local" />
              <UCheckbox v-model="showEmpty" label="Mostrar zerados" />
            </template>
          </div>
          <div v-if="tab === 'lots' && (filteredProduct || locationId || showEmpty)" class="mt-2 flex flex-wrap items-center gap-2 text-sm">
            <UBadge v-if="filteredProduct" :label="filteredProduct" color="neutral" variant="subtle" />
            <UButton label="Limpar filtros" size="xs" color="neutral" variant="ghost" @click="clearFilters" />
          </div>

          <!-- Por produto -->
          <ul v-if="tab === 'products'" class="mt-3 divide-y divide-default">
            <li v-for="p in products" :key="p.product.id">
              <button type="button" class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40" data-testid="stock-product" @click="showLots(p)">
                <div class="min-w-0 basis-full sm:basis-0 sm:flex-1">
                  <p class="truncate font-medium text-highlighted">
                    {{ p.product.name }}
                  </p>
                  <p class="flex flex-wrap items-center gap-1.5 text-xs text-muted">
                    <template v-if="p.lots">
                      {{ p.lots }} {{ p.lots === 1 ? 'lote' : 'lotes' }} · mais antigo
                      <StockWeekdayChip :weekday="p.oldestWeekday!" />
                      <template v-if="p.nextExpiry">
                        · vence {{ date(p.nextExpiry) }}
                      </template>
                    </template>
                    <template v-else>
                      Sem estoque
                    </template>
                    <template v-if="!p.shelfLifeDays">
                      · sem validade cadastrada
                    </template>
                  </p>
                </div>
                <div class="ml-auto flex items-center gap-3">
                  <UBadge :label="lotStateLabels[p.state]" :color="lotStateColors[p.state]" variant="subtle" />
                  <div class="w-32 text-right">
                    <p class="font-semibold text-highlighted">
                      {{ qty(p.balance, p.stockUnit) }}
                    </p>
                    <p v-if="Number(p.selectBalance)" class="text-xs font-medium text-primary" data-testid="stock-select-balance">
                      + {{ qty(p.selectBalance, p.stockUnit) }} Select
                    </p>
                    <p v-if="Number(p.held)" class="text-xs text-warning" data-testid="stock-held-balance">
                      {{ qty(p.held, p.stockUnit) }} em avaliação
                    </p>
                    <p v-if="Number(p.reserved)" class="text-xs" :class="Number(p.available) < 0 ? 'text-error' : 'text-muted'">
                      {{ qty(p.reserved, p.stockUnit) }} em pedidos
                    </p>
                  </div>
                </div>
              </button>
            </li>
          </ul>

          <!-- Em avaliação -->
          <template v-else-if="tab === 'held'">
            <p class="mt-3 text-sm text-muted">
              Lotes fora da venda até alguém avaliar e liberar. Abra o lote para ver as fotos e liberar.
            </p>
            <ul class="mt-2 divide-y divide-default" data-testid="held-list">
              <li v-for="h in held" :key="h.id">
                <button type="button" class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40" data-testid="held-lot" @click="openLot(h.id)">
                  <div class="flex w-28 shrink-0 flex-col gap-1">
                    <span class="font-semibold text-highlighted">{{ h.code }}</span>
                    <StockWeekdayChip :weekday="h.weekday" />
                  </div>
                  <div class="min-w-0 flex-1">
                    <p class="truncate font-medium text-highlighted">
                      {{ h.product.name }}
                    </p>
                    <p class="text-sm text-warning">
                      {{ h.holdReason }}
                    </p>
                    <p class="truncate text-xs text-muted">
                      desde {{ formatDateTime(h.heldAt) }}<template v-if="h.heldBy">
                        · {{ h.heldBy }}
                      </template> · <template v-if="boxes.multi.value && !unitQuery">{{ h.unit.name }}, </template>{{ h.location }}<template v-if="h.photos">
                        · {{ h.photos }} {{ h.photos === 1 ? 'foto' : 'fotos' }}
                      </template>
                    </p>
                  </div>
                  <span class="w-24 text-right font-semibold text-highlighted">{{ qty(h.balance, h.stockUnit) }}</span>
                </button>
              </li>
            </ul>
            <p v-if="!held?.length" class="mt-6 text-center text-sm text-muted">
              Nenhum lote em avaliação.
            </p>
          </template>

          <!-- Lotes -->
          <ul v-else class="mt-3 divide-y divide-default">
            <li v-for="l in lots" :key="l.id">
              <button type="button" class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40" data-testid="stock-lot" @click="openLot(l.id)">
                <div class="flex w-28 shrink-0 flex-col gap-1">
                  <span class="font-semibold text-highlighted">{{ l.code }}</span>
                  <StockWeekdayChip :weekday="l.weekday" />
                </div>
                <div class="min-w-0 flex-1">
                  <p class="flex items-center gap-2 truncate font-medium text-highlighted">
                    {{ l.product.name }}
                    <UBadge v-if="l.line === 'select'" label="Select" color="primary" variant="solid" size="sm" />
                    <span v-if="l.parentCode" class="text-xs font-normal text-muted">de {{ l.parentCode }}</span>
                    <UBadge v-if="l.holdReason" label="Em avaliação" color="warning" variant="subtle" size="sm" icon="i-lucide-shield-alert" />
                    <UBadge v-if="l.priorityReason" label="Sai antes" color="info" variant="subtle" size="sm" icon="i-lucide-arrow-up-circle" />
                    <span v-if="l.photos" class="flex items-center gap-0.5 text-xs font-normal text-muted" :aria-label="`${l.photos} fotos`"><UIcon name="i-lucide-camera" class="size-3.5" />{{ l.photos }}</span>
                  </p>
                  <p class="truncate text-xs text-muted">
                    {{ l.supplier.name }}<template v-if="l.purchaseMode === 'consignment'">
                      (consignação)
                    </template> · <template v-if="boxes.multi.value && !unitQuery">{{ l.unit.name }}, </template>{{ l.location.name }} · entrou {{ date(l.receivedOn) }}, {{ ageText(l.ageDays) }}
                  </p>
                </div>
                <div class="flex items-center gap-3">
                  <UBadge :label="Number(l.balance) ? lotStateLabels[l.state] : 'Zerado'" :color="Number(l.balance) ? lotStateColors[l.state] : 'neutral'" variant="subtle" />
                  <span class="w-24 text-right font-semibold text-highlighted">{{ qty(l.balance, l.stockUnit) }}</span>
                </div>
              </button>
            </li>
          </ul>
          <p v-if="tab === 'lots' && !lots?.length && !pendingLots" class="mt-6 text-center text-sm text-muted">
            Nenhum lote.
          </p>
        </UPageCard>
      </div>

      <StockLotDetailPanel v-model:open="detailOpen" :lot-id="detailId" />
    </template>
  </UDashboardPanel>
</template>
