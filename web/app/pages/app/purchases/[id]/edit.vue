<script setup lang="ts">
import type { PurchaseOrder } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'purchases.edit' })
useHead({ title: 'Alterar pedido de compra · CEASA Fruit' })

// Alterar um pedido de compra (só enquanto nada chegou).
const route = useRoute()
const api = useApi()
const id = Number(route.params.id)
const { data: order } = await useAsyncData(`purchase-edit-${id}`, async () => {
  const { data, error } = await api.GET('/purchases/{id}', { params: { path: { id } } })
  if (error) throw createError({ statusCode: 404, statusMessage: 'Pedido não encontrado' })
  return data as PurchaseOrder
})
</script>

<template>
  <PurchasesOrderForm v-if="order?.editable" :order="order" />
  <UDashboardPanel v-else id="purchase-locked">
    <template #header>
      <AppNavbar />
    </template>
    <template #body>
      <UAlert
        class="mx-auto max-w-xl"
        color="warning"
        variant="subtle"
        icon="i-lucide-lock"
        title="Este pedido não pode mais ser alterado"
        description="Só dá para alterar enquanto nada chegou e o pedido está aberto."
        :actions="[{ label: 'Voltar para o pedido', to: `/app/purchases/${id}`, color: 'warning', variant: 'outline' }]"
      />
    </template>
  </UDashboardPanel>
</template>
