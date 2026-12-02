<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'sales.edit' })
useHead({ title: 'Nova venda · CEASA Fruit' })

// ?pedidoSite=ID: confirmar um pedido do site (a venda nasce preenchida).
const route = useRoute()
const api = useApi()
const orderId = Number(route.query.pedidoSite) || null
const { data: webOrder } = await useAsyncData(`web-order-sale-${orderId}`, async () => {
  if (!orderId) return null
  const { data } = await api.GET('/web-orders/{id}', { params: { path: { id: orderId } } })
  return data ?? null
})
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
  <SalesSaleForm v-else :key="orderId ?? 0" :sale="null" :web-order="webOrder" />
</template>
