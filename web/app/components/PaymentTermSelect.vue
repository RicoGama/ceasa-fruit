<script setup lang="ts">
import type { PaymentTerm, PaymentTermRef } from '~/types'

// Escolha da condição de pagamento (fornecedor, cliente; depois venda e compra).
// v-model é o id da condição (ou null). current é a condição já gravada: se
// ela foi inativada, continua aparecendo para não sumir da tela.
const model = defineModel<number | null>({ default: null })
const props = defineProps<{ current?: PaymentTermRef | null }>()

const api = useApi()
const { data, refresh } = await useAsyncData('payment-terms-active', async () => {
  const { data } = await api.GET('/payment-terms')
  return (data?.items ?? []) as PaymentTerm[]
})
useLiveRefresh('payment_terms', refresh)

const items = computed(() => {
  const list = (data.value ?? []).map(t => ({ value: t.id, label: t.name, description: termDescription(t.days) }))
  const c = props.current
  if (c && !list.some(i => i.value === c.id)) {
    list.push({ value: c.id, label: `${c.name} (inativa)`, description: termDescription(c.days) })
  }
  return [{ value: null as number | null, label: 'Nenhuma', description: '' }, ...list]
})
</script>

<template>
  <USelect v-model="model" :items="items" placeholder="Escolha a condição" class="w-full" data-testid="payment-term-select" />
</template>
