<script setup lang="ts">
import type { StockEntry } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock.view' })
useHead({ title: 'Entrada de mercadoria · CEASA Fruit' })

// Uma entrada de mercadoria e os lotes dela, com as etiquetas para imprimir.
const route = useRoute()
const api = useApi()
const id = Number(route.params.id)
const { data: entry, refresh } = await useAsyncData(`stock-entry-${id}`, async () => {
  const { data, error } = await api.GET('/stock/entries/{id}', { params: { path: { id } } })
  if (error) throw createError({ statusCode: 404, statusMessage: 'Entrada não encontrada' })
  return data as StockEntry
})
useLiveRefresh('stock', refresh)

const copies = ref(1)
function printLabels() {
  if (!entry.value) return
  window.open(`/app/stock/labels?lots=${entry.value.lots.map(l => l.id).join(',')}&copies=${copies.value}`, '_blank')
}
const unit = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const qty = (s: string, u: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${unit(u)}`
const detailOpen = ref(false)
const detailId = ref<number | null>(null)
</script>

<template>
  <UDashboardPanel id="stock-entry">
    <template #header>
      <AppNavbar :title="entry ? `Entrada de ${entry.supplier.name}` : undefined">
        <template #right>
          <AuditHistoryButton v-if="entry" entity-type="stock_entry" :entity-id="entry.id" :title="`Entrada de ${entry.supplier.name}`" />
        </template>
      </AppNavbar>
    </template>
    <template #body>
      <div v-if="entry" class="mx-auto w-full max-w-4xl space-y-5">
        <UPageCard variant="subtle">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <p class="text-lg font-bold text-highlighted">
                {{ entry.supplier.name }}
              </p>
              <p class="flex flex-wrap items-center gap-2 text-sm text-muted">
                {{ formatDate(`${entry.receivedOn}T12:00:00`) }}
                <StockWeekdayChip v-if="entry.lots[0]" :weekday="entry.lots[0].weekday" />
                · {{ purchaseModeLabels[entry.purchaseMode] }}{{ entry.consignmentCommission ? ` ${Number(entry.consignmentCommission).toLocaleString('pt-BR')}%` : '' }}
                <template v-if="entry.documentNumber">
                  · {{ entry.documentNumber }}
                </template>
                · por {{ entry.createdBy ?? 'Sistema' }}
              </p>
            </div>
            <div class="flex items-end gap-2">
              <UFormField label="Etiquetas por lote" help="Uma por pilha ou pallet">
                <UInputNumber v-model="copies" :min="1" :max="20" class="w-28" />
              </UFormField>
              <UButton label="Imprimir etiquetas" icon="i-lucide-printer" data-testid="entry-print" @click="printLabels" />
            </div>
          </div>
        </UPageCard>

        <UAlert
          v-if="entry.purchaseOrderId"
          color="info"
          variant="subtle"
          icon="i-lucide-clipboard-list"
          :title="`Recebeu o pedido de compra PC${entry.purchaseOrderId}`"
          :actions="[{ label: 'Ver o pedido', to: `/app/purchases/${entry.purchaseOrderId}`, color: 'neutral', variant: 'outline' }]"
        />
        <UPageCard title="Lotes" description="Abra o lote para tirar as fotos do recebimento ou pôr em avaliação.">
          <ul class="divide-y divide-default">
            <li v-for="l in entry.lots" :key="l.id">
              <button type="button" class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left hover:bg-elevated/40" data-testid="entry-lot" @click="detailId = l.id; detailOpen = true">
                <span class="w-20 font-semibold text-highlighted">{{ l.code }}</span>
                <span class="min-w-0 flex-1">
                  <span class="flex flex-wrap items-center gap-2 font-medium text-highlighted">
                    <span class="truncate">{{ l.product.name }}</span>
                    <UBadge v-if="l.holdReason" label="Em avaliação" color="warning" variant="subtle" size="sm" icon="i-lucide-shield-alert" />
                    <span v-if="l.photos" class="flex items-center gap-0.5 text-xs font-normal text-muted"><UIcon name="i-lucide-camera" class="size-3.5" />{{ l.photos }}</span>
                  </span>
                  <span class="block truncate text-xs text-muted">{{ l.location.name }}<template v-if="l.expiresOn"> · vence {{ formatDate(`${l.expiresOn}T12:00:00`) }}</template><template v-if="l.avgWeightKg"> · {{ Number(l.avgWeightKg).toLocaleString('pt-BR') }} kg/{{ unit(l.stockUnit) }}</template></span>
                </span>
                <span class="text-right">
                  <span class="block font-semibold text-highlighted">{{ qty(l.balance, l.stockUnit) }}</span>
                  <span class="block text-xs text-muted">de {{ qty(l.quantity, l.stockUnit) }}</span>
                </span>
              </button>
            </li>
          </ul>
        </UPageCard>
      </div>
      <StockLotDetailPanel v-model:open="detailOpen" :lot-id="detailId" />
    </template>
  </UDashboardPanel>
</template>
