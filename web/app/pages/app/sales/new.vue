<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'sales.edit' })
useHead({ title: 'Nova venda · CEASA Fruit' })

// ?pedidoSite=ID: confirmar um pedido do site (a venda nasce preenchida).
// ?pedido=ID: lançar a venda de um pedido da caixa de entrada (o texto e os
// anexos ficam à vista enquanto se lança; a venda fica ligada a ele).
const route = useRoute()
const api = useApi()
const orderId = Number(route.query.pedidoSite) || null
const { data: webOrder } = await useAsyncData(`web-order-sale-${orderId}`, async () => {
  if (!orderId) return null
  const { data } = await api.GET('/web-orders/{id}', { params: { path: { id: orderId } } })
  return data ?? null
})
const inboxId = Number(route.query.pedido) || null
const { data: inboxOrder } = await useAsyncData(`inbox-sale-${inboxId}`, async () => {
  if (!inboxId) return null
  const { data } = await api.GET('/inbox/{id}', { params: { path: { id: inboxId } } })
  return data ?? null
})
// Pedido do site aberto pela caixa de entrada: segue o fluxo do pedido do site.
if (inboxOrder.value?.source === 'site' && inboxOrder.value.webOrderId) {
  await navigateTo(`/app/sales/new?pedidoSite=${inboxOrder.value.webOrderId}`, { replace: true })
}
const inboxDone = computed(() => !!inboxOrder.value && !['new', 'in_progress'].includes(inboxOrder.value.status))
</script>

<template>
  <UDashboardPanel v-if="orderId && webOrder && webOrder.status !== 'pending'" id="web-order-done">
    <template #header>
      <AppNavbar />
    </template>
    <template #body>
      <UAlert
        color="warning"
        variant="subtle"
        icon="i-lucide-info"
        :title="`O pedido do site nº ${webOrder.id} não está mais aguardando`"
        :description="webOrder.status === 'accepted' ? `Já virou a venda nº ${webOrder.saleNumber}.` : 'Ele foi recusado ou cancelado.'"
        class="mx-auto max-w-2xl"
      />
    </template>
  </UDashboardPanel>
  <UDashboardPanel v-else-if="inboxId && inboxOrder && inboxDone" id="inbox-order-done">
    <template #header>
      <AppNavbar />
    </template>
    <template #body>
      <UAlert
        color="warning"
        variant="subtle"
        icon="i-lucide-info"
        :title="`O pedido recebido nº ${inboxOrder.id} já foi atendido`"
        :description="inboxOrder.status === 'converted' ? `Já virou a venda nº ${inboxOrder.saleNumber}.` : 'Ele foi descartado. Reabra na caixa de pedidos para lançar a venda.'"
        :actions="[{ label: 'Abrir na caixa de pedidos', to: `/app/sales/inbox?pedido=${inboxOrder.id}`, color: 'warning', variant: 'outline' }]"
        class="mx-auto max-w-2xl"
      />
    </template>
  </UDashboardPanel>
  <SalesSaleForm v-else :key="orderId ?? inboxId ?? 0" :sale="null" :web-order="webOrder" :inbox-order="inboxOrder" />
</template>
