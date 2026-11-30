<script setup lang="ts">
import type { SaleDetail } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.edit' })
useHead({ title: 'Alterar venda · CEASA Fruit' })

// Alterar um pedido ainda confirmado (antes de separar).
const route = useRoute()
const api = useApi()
const id = Number(route.params.id)
const { data: sale, error } = await useAsyncData(`sale-${id}`, async () => {
  const { data, error } = await api.GET('/sales/{id}', { params: { path: { id } } })
  if (error) throw createError({ statusCode: 404, statusMessage: apiErrorMessage(error) })
  return data as SaleDetail
})
</script>

<template>
  <SalesSaleForm v-if="sale?.editable" :sale="sale" />
  <UDashboardPanel v-else id="sale-locked">
    <template #header>
      <AppNavbar />
    </template>
    <template #body>
      <UAlert
        class="mx-auto max-w-xl"
        color="warning"
        variant="subtle"
        icon="i-lucide-lock"
        :title="error ? 'Venda não encontrada' : 'Esta venda não pode mais ser alterada'"
        description="Só dá para alterar enquanto a venda está confirmada (antes de separar)."
        :actions="[{ label: 'Voltar para as vendas', to: '/app/sales', color: 'warning', variant: 'outline' }]"
      />
    </template>
  </UDashboardPanel>
</template>
