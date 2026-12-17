<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })
useHead({ title: 'Minhas cotações · Área do cliente' })

type WebOrder = components['schemas']['WebOrder']
const api = useApi()
const { data, pending } = await useAsyncData('portal-orders', async () => {
  const { data } = await api.GET('/portal/orders')
  return (data?.items ?? []) as WebOrder[]
})
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const day = (s: string) => formatDate(`${s}T12:00:00`)
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="text-2xl font-bold text-highlighted">
        Minhas cotações
      </h1>
      <UButton label="Nova cotação" icon="i-lucide-plus" to="/portal/produtos" />
    </div>
    <ul v-if="data?.length" class="divide-y divide-default rounded-xl border border-default">
      <li v-for="o in data" :key="o.id">
        <NuxtLink :to="`/portal/pedidos/${o.id}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 p-3 transition hover:bg-elevated/60" data-testid="portal-order">
          <div class="w-28 shrink-0">
            <p class="font-medium text-highlighted">
              Cotação nº {{ o.id }}
            </p>
            <p class="text-xs text-muted">
              {{ formatDate(o.createdAt) }}
            </p>
          </div>
          <p class="min-w-0 flex-1 text-sm text-muted">
            {{ o.itemCount === 1 ? '1 item' : `${o.itemCount} itens` }}<template v-if="o.store">
              · Loja {{ o.store.name }}
            </template> · {{ deliveryModeLabels[o.deliveryMode] }} {{ day(o.desiredDate) }}
          </p>
          <UBadge :label="o.status === 'accepted' && o.saleNumber ? `Virou o pedido nº ${o.saleNumber}` : webOrderStatusLabels[o.status]" :color="webOrderStatusColors[o.status]" variant="subtle" />
          <span class="w-28 text-right font-semibold text-highlighted">{{ money(o.estimatedTotal) }}<span v-if="o.unpricedCount" class="text-muted">+</span></span>
        </NuxtLink>
      </li>
    </ul>
    <p v-else-if="!pending" class="py-10 text-center text-sm text-muted">
      Nenhuma cotação ainda. Monte o seu mix no catálogo.
    </p>
  </div>
</template>
