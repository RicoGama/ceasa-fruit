<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })
useHead({ title: 'Minhas compras · Área do cliente' })

type Purchase = components['schemas']['PortalPurchase']

const api = useApi()
const page = ref(1)
const pageSize = 20
const status = ref<'all' | Purchase['status']>('all')
watch(status, () => { page.value = 1 })

const { data, pending } = await useAsyncData('portal-purchases', async () => {
  const { data } = await api.GET('/portal/purchases', {
    params: { query: { page: page.value, pageSize, status: status.value === 'all' ? undefined : status.value } },
  })
  return data ?? { items: [] as Purchase[], total: 0, openTotal: '0.00', overdueTotal: '0.00' }
}, { watch: [page, status] })

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const day = (s: string) => formatDate(`${s}T12:00:00`)
</script>

<template>
  <div class="space-y-4">
    <h1 class="text-2xl font-bold text-highlighted">
      Minhas compras
    </h1>

    <div class="grid grid-cols-2 gap-3 sm:max-w-md">
      <div class="rounded-xl border border-default p-3" data-testid="portal-open-total">
        <p class="text-xs text-muted">
          Falta pagar
        </p>
        <p class="text-lg font-bold text-highlighted">
          {{ money(data?.openTotal ?? '0') }}
        </p>
      </div>
      <div class="rounded-xl border p-3" :class="Number(data?.overdueTotal) ? 'border-error/40 bg-error/5' : 'border-default'" data-testid="portal-overdue-total">
        <p class="text-xs text-muted">
          Vencido
        </p>
        <p class="text-lg font-bold" :class="Number(data?.overdueTotal) ? 'text-error' : 'text-highlighted'">
          {{ money(data?.overdueTotal ?? '0') }}
        </p>
      </div>
    </div>

    <UTabs
      v-model="status"
      :items="[{ label: 'Todas', value: 'all' }, { label: 'Confirmadas', value: 'confirmed' }, { label: 'Separadas', value: 'separated' }, { label: 'Entregues', value: 'delivered' }, { label: 'Canceladas', value: 'cancelled' }]"
      :content="false"
      size="sm"
      class="w-full overflow-x-auto sm:w-fit"
    />

    <ul v-if="data?.items.length" class="divide-y divide-default rounded-xl border border-default">
      <li v-for="p in data.items" :key="p.id">
        <NuxtLink :to="`/portal/compras/${p.id}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 p-3 transition hover:bg-elevated/60" data-testid="portal-purchase">
          <div class="w-24 shrink-0">
            <p class="font-medium text-highlighted">
              nº {{ p.number }}
            </p>
            <p class="text-xs text-muted">
              {{ formatDate(p.soldAt) }}
            </p>
          </div>
          <div class="min-w-0 flex-1 text-sm text-muted">
            {{ p.itemCount === 1 ? '1 item' : `${p.itemCount} itens` }} · {{ deliveryModeLabels[p.deliveryMode] }}
            <span v-if="Number(p.openAmount) && p.nextDue" class="block sm:inline">
              <span class="hidden sm:inline">·</span> falta {{ money(p.openAmount) }}, próxima em {{ day(p.nextDue) }}
            </span>
          </div>
          <UBadge :label="saleStatusLabels[p.status]" :color="saleStatusColors[p.status]" variant="subtle" />
          <span class="w-28 text-right font-semibold text-highlighted">{{ money(p.total) }}</span>
          <UIcon name="i-lucide-chevron-right" class="hidden size-4 text-muted sm:block" />
        </NuxtLink>
      </li>
    </ul>
    <p v-else-if="!pending" class="py-10 text-center text-sm text-muted">
      Nenhuma compra.
    </p>
    <UPagination v-if="(data?.total ?? 0) > pageSize" v-model:page="page" :total="data?.total ?? 0" :items-per-page="pageSize" class="justify-center" />
  </div>
</template>
