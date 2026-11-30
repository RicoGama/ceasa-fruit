<script setup lang="ts">
// Escolha da tabela de preço de um cliente. v-model é o id (ou null = preço
// do dia). current é a já gravada: se foi inativada, continua aparecendo.
const model = defineModel<number | null>({ default: null })
const props = defineProps<{ current?: { id: number, name: string, active: boolean } | null }>()

const api = useApi()
const { data, refresh } = await useAsyncData('price-tables-active', async () => {
  const { data } = await api.GET('/price-tables', { params: { query: { active: 'true' } } })
  return data?.items ?? []
})
useLiveRefresh('price_tables', refresh)

const items = computed(() => {
  const list = (data.value ?? []).map(t => ({ value: t.id as number | null, label: t.name, description: priceTableDescription(t.adjustmentPercent, t.itemCount) }))
  const c = props.current
  if (c && !list.some(i => i.value === c.id)) list.push({ value: c.id, label: `${c.name} (inativa)`, description: '' })
  return [{ value: null as number | null, label: 'Preço do dia (sem tabela)', description: '' }, ...list]
})
</script>

<template>
  <USelect v-model="model" :items="items" class="w-full" data-testid="price-table-select" />
</template>
