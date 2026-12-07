<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'receivables.view' })
useHead({ title: 'Cartões a receber · CEASA Fruit' })

// Cartões a receber: quando cada maquininha vai depositar o que foi recebido
// em cartão (e Pix pela maquininha), já sem a taxa. Serve para saber o que
// entra em cada dia e conferir com o extrato da credenciadora.

const api = useApi()
const iso = (d: Date) => d.toLocaleDateString('sv-SE')
const addDays = (d: Date, n: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n)
const filters = reactive({ from: iso(new Date()), to: iso(addDays(new Date(), 30)), acquirerId: 0 }) // 0 = todas

const { data: acquirers } = await useAsyncData('card-acquirers-all', async () => {
  const { data } = await api.GET('/card-acquirers', { params: { query: { includeInactive: true } } })
  return data?.items ?? []
})
const acquirerItems = computed(() => [
  { value: 0, label: 'Todas as maquininhas' },
  ...(acquirers.value ?? []).map(a => ({ value: a.id, label: a.name })),
])

const { data, refresh, pending } = await useAsyncData('card-settlements', async () => {
  const { data } = await api.GET('/card-settlements', { params: { query: { from: filters.from, to: filters.to, acquirerId: filters.acquirerId || undefined } } })
  return data ?? { items: [], days: [], total: '0.00' }
}, { watch: [() => filters.from, () => filters.to, () => filters.acquirerId] })
useLiveRefresh('receivables', refresh)

const groups = computed(() => (data.value?.days ?? []).map(d => ({ ...d, items: (data.value?.items ?? []).filter(i => i.expectedOn === d.date) })))
const brl = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const dayLabel = (s: string) => {
  const d = new Date(`${s}T12:00:00`)
  const today = iso(new Date())
  const prefix = s === today ? 'Hoje · ' : s === iso(addDays(new Date(), 1)) ? 'Amanhã · ' : ''
  const text = d.toLocaleDateString('pt-BR', { weekday: 'long', day: '2-digit', month: '2-digit', year: 'numeric' })
  return prefix + text.charAt(0).toUpperCase() + text.slice(1) // "Quarta-feira, 06/01/2027"
}
const modalityText = (m: string, n: number, total: number) => (m === 'debit' ? 'Débito' : m === 'pix' ? 'Pix' : total > 1 ? `Crédito ${total}x` : 'Crédito à vista')
function preset(days: number) {
  filters.from = iso(new Date())
  filters.to = iso(addDays(new Date(), days))
}
</script>

<template>
  <UDashboardPanel id="card-settlements">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UPageCard
          title="Cartões a receber"
          description="O que cada maquininha vai depositar, por dia, já sem a taxa. Confira com o extrato da credenciadora; a data pode cair no próximo dia útil."
        >
          <div class="flex flex-wrap items-end gap-3">
            <UFormField label="De">
              <UInput v-model="filters.from" type="date" />
            </UFormField>
            <UFormField label="Até">
              <UInput v-model="filters.to" type="date" :min="filters.from" />
            </UFormField>
            <UFormField label="Maquininha" class="min-w-48">
              <USelect v-model="filters.acquirerId" :items="acquirerItems" class="w-full" />
            </UFormField>
            <div class="flex gap-1">
              <UButton label="7 dias" size="sm" color="neutral" variant="outline" @click="preset(7)" />
              <UButton label="30 dias" size="sm" color="neutral" variant="outline" @click="preset(30)" />
              <UButton label="90 dias" size="sm" color="neutral" variant="outline" @click="preset(90)" />
            </div>
          </div>

          <div class="flex items-baseline justify-between rounded-xl bg-elevated px-4 py-3">
            <span class="text-sm text-muted">Total previsto no período</span>
            <span class="text-xl font-bold text-highlighted" data-testid="settlements-total">{{ brl(data?.total ?? 0) }}</span>
          </div>

          <div v-for="g in groups" :key="g.date" class="space-y-1" data-testid="settlement-day">
            <div class="flex items-baseline justify-between border-b border-default pb-1">
              <p class="text-sm font-semibold text-highlighted">
                {{ dayLabel(g.date) }}
              </p>
              <p class="text-sm font-semibold text-highlighted">
                {{ brl(g.total) }}
              </p>
            </div>
            <ul class="divide-y divide-default text-sm">
              <li v-for="i in g.items" :key="i.id" class="flex flex-wrap items-center justify-between gap-x-3 py-1.5">
                <span class="min-w-0">
                  <span class="text-default">{{ i.acquirerName }} · {{ modalityText(i.modality, i.number, i.installments) }}<template v-if="i.installments > 1"> · parcela {{ i.number }}/{{ i.installments }}</template></span>
                  <span class="text-muted">
                    · <ULink :to="`/app/sales?venda=${i.saleId}`" class="text-primary">venda nº {{ i.saleNumber }}</ULink>
                    <template v-if="i.customerName"> · {{ i.customerName }}</template>
                    · recebido {{ formatDate(`${i.receivedOn}T12:00:00`) }}
                    <template v-if="i.authorization"> · NSU {{ i.authorization }}</template>
                  </span>
                </span>
                <span class="font-medium text-highlighted">{{ brl(i.amount) }}</span>
              </li>
            </ul>
          </div>
          <p v-if="!pending && !groups.length" class="py-6 text-center text-sm text-muted">
            Nenhum repasse previsto nesse período.
          </p>
        </UPageCard>
      </div>
    </template>
  </UDashboardPanel>
</template>
