<script setup lang="ts">
import type { PurchaseSummary } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'purchases.view' })
useHead({ title: 'Pedidos de compra · CEASA Fruit' })

// Pedidos aos fornecedores: o que ainda vai chegar primeiro (atrasados em
// destaque). Abrir um pedido mostra o que chegou de cada produto.
const api = useApi()
const auth = useAuthStore()
const boxes = useUnits()
const tab = ref<'pending' | 'received' | 'closed' | ''>('pending')
const unitFilter = ref<number>(boxes.current.value ?? 0)
watch(boxes.current, (v) => { unitFilter.value = v ?? 0 })
const { data: orders, refresh, pending: loading } = await useAsyncData('purchases-list', async () => {
  const unitId = boxes.multi.value && unitFilter.value ? unitFilter.value : undefined
  const { data } = await api.GET('/purchases', { params: { query: { status: tab.value === 'closed' ? undefined : tab.value, unitId, limit: 200 } } })
  const items = (data?.items ?? []) as PurchaseSummary[]
  return tab.value === 'closed' ? items.filter(o => o.status === 'closed' || o.status === 'cancelled') : items
}, { watch: [tab, unitFilter] })
useLiveRefresh('purchases', refresh)
useLiveRefresh('stock', refresh)

const day = (s: string) => formatDate(`${s}T12:00:00`)
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
</script>

<template>
  <UDashboardPanel id="purchases">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton label="Reposição" icon="i-lucide-calculator" color="neutral" variant="outline" to="/app/purchases/replenishment" />
          <UButton v-if="auth.can('purchases.edit')" label="Novo pedido" icon="i-lucide-plus" to="/app/purchases/new" data-testid="po-new" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-4">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
          <UTabs
            v-model="tab"
            :items="[{ label: 'A receber', value: 'pending' }, { label: 'Recebidos', value: 'received' }, { label: 'Fechados e cancelados', value: 'closed' }, { label: 'Todos', value: '' }]"
            :content="false"
            size="sm"
            class="w-full sm:w-fit"
          />
          <USelect v-if="boxes.multi.value" v-model="unitFilter" :items="boxes.items(true)" class="w-full sm:w-44" aria-label="Box" />
        </div>

        <UPageCard>
          <ul class="divide-y divide-default" data-testid="po-list">
            <li v-for="o in orders" :key="o.id">
              <NuxtLink :to="`/app/purchases/${o.id}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-3 hover:bg-elevated/40" data-testid="po-row">
                <span class="w-16 shrink-0 font-semibold text-highlighted">{{ o.code }}</span>
                <span class="min-w-0 flex-1">
                  <span class="block truncate font-medium text-highlighted">{{ o.supplier.name }}</span>
                  <span class="block truncate text-xs text-muted">
                    {{ o.lines }} {{ o.lines === 1 ? 'produto' : 'produtos' }}<template v-if="o.pendingLines && o.status === 'partial'">
                      · {{ o.pendingLines }} ainda {{ o.pendingLines === 1 ? 'falta' : 'faltam' }}
                    </template><template v-if="boxes.multi.value && !unitFilter">
                      · {{ o.unit.name }}
                    </template> · feito {{ formatDate(o.createdAt) }}<template v-if="Number(o.total)">
                      · {{ money(o.total) }}
                    </template>
                  </span>
                </span>
                <span class="flex items-center gap-2">
                  <span v-if="o.expectedOn" class="text-sm" :class="o.late ? 'font-semibold text-error' : 'text-muted'">
                    {{ o.late ? 'Atrasado:' : 'Entrega' }} {{ day(o.expectedOn) }}
                  </span>
                  <UBadge :label="purchaseStatusLabels[o.status]" :color="purchaseStatusColors[o.status]" variant="subtle" />
                </span>
              </NuxtLink>
            </li>
          </ul>
          <p v-if="!orders?.length && !loading" class="py-6 text-center text-sm text-muted">
            {{ tab === 'pending' ? 'Nenhum pedido a receber.' : 'Nenhum pedido.' }}
          </p>
        </UPageCard>
      </div>
    </template>
  </UDashboardPanel>
</template>
