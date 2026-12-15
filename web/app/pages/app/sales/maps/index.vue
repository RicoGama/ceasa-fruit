<script setup lang="ts">
import type { StoreOrderSummary } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Mapas de lojas · CEASA Fruit' })

// Mapas de pedido por lojas: a rede manda a grade produto × loja; cada mapa
// confirmado vira uma venda por loja.
const api = useApi()
const auth = useAuthStore()
type Tab = 'draft' | 'confirmed' | 'cancelled' | 'all'
const tab = ref<Tab>('draft')
const { data, refresh, pending } = await useAsyncData('store-orders', async () => {
  const { data } = await api.GET('/store-orders', { params: { query: { status: tab.value === 'all' ? undefined : tab.value } } })
  return (data?.items ?? []) as StoreOrderSummary[]
}, { watch: [tab] })
useLiveRefresh('store_orders', refresh)
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const day = (s: string) => formatDate(`${s}T12:00:00`)
</script>

<template>
  <UDashboardPanel id="store-orders">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="auth.can('sales.edit')" label="Novo mapa" icon="i-lucide-plus" to="/app/sales/maps/new" data-testid="map-new" />
        </template>
      </AppNavbar>
    </template>
    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-4">
        <p class="text-sm text-muted">
          Pedido de rede de supermercados numa grade produto × loja. Importe a planilha que o cliente manda; ao confirmar, sai uma venda para cada loja.
        </p>
        <UPageCard :ui="{ container: 'min-w-0' }">
          <UTabs
            v-model="tab"
            :items="[{ label: 'Rascunhos', value: 'draft' }, { label: 'Confirmados', value: 'confirmed' }, { label: 'Cancelados', value: 'cancelled' }, { label: 'Todos', value: 'all' }]"
            :content="false"
            size="sm"
            :ui="{ root: 'items-start', list: 'w-max min-w-full', trigger: 'shrink-0' }"
            class="w-full min-w-0 overflow-x-auto sm:w-fit"
          />
          <ul v-if="data?.length" class="mt-3 divide-y divide-default">
            <li v-for="m in data" :key="m.id">
              <NuxtLink :to="`/app/sales/maps/${m.id}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-3" data-testid="map-row">
                <div class="w-24 shrink-0">
                  <p class="font-medium text-highlighted">
                    Mapa {{ m.id }}
                  </p>
                  <p class="text-xs text-muted">
                    {{ day(m.deliveryDate) }}
                  </p>
                </div>
                <div class="min-w-0 flex-1">
                  <p class="truncate font-medium text-highlighted">
                    {{ m.customerName }}
                  </p>
                  <p class="truncate text-xs text-muted">
                    {{ m.stores }} lojas · {{ m.lines }} produtos<template v-if="m.sourceFile">
                      · {{ m.sourceFile }}
                    </template>
                  </p>
                </div>
                <UBadge :label="storeOrderStatusLabels[m.status]" :color="storeOrderStatusColors[m.status]" variant="subtle" />
                <span class="w-28 text-right font-semibold text-highlighted">{{ money(m.total) }}</span>
              </NuxtLink>
            </li>
          </ul>
          <p v-else-if="!pending" class="mt-6 text-center text-sm text-muted">
            Nenhum mapa.
          </p>
        </UPageCard>
      </div>
    </template>
  </UDashboardPanel>
</template>
