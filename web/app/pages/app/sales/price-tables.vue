<script setup lang="ts">
import type { PriceTable } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Tabelas de preço · CEASA Fruit' })

// Tabelas de preço dos clientes especiais (api/internal/price). O cliente
// escolhe a tabela no cadastro dele.

const api = useApi()
const auth = useAuthStore()
const route = useRoute()
const canEdit = computed(() => auth.can('prices.edit'))
const showInactive = ref(false)

const { data, refresh, pending } = await useAsyncData('price-tables', async () => {
  const { data } = await api.GET('/price-tables', { params: { query: { active: showInactive.value ? 'all' : 'true' } } })
  return (data?.items ?? []) as PriceTable[]
}, { watch: [showInactive] })
useLiveRefresh('price_tables', refresh)

const formOpen = ref(false)
const editing = ref<PriceTable | null>(null)
function startNew() {
  editing.value = null
  formOpen.value = true
}
async function startEdit(id: number) {
  const { data } = await api.GET('/price-tables/{id}', { params: { path: { id } } })
  if (!data) return
  editing.value = data as PriceTable
  formOpen.value = true
}
// Link do histórico: /app/sales/price-tables?tabela=3
onMounted(() => {
  const id = Number(route.query.tabela)
  if (id && canEdit.value) startEdit(id)
})
</script>

<template>
  <UDashboardPanel id="price-tables">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="canEdit" label="Nova tabela" icon="i-lucide-plus" @click="startNew" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-4">
        <p class="text-sm text-muted">
          Para clientes com preço especial: um ajuste sobre o preço do dia (ex.: 5% abaixo) e, se quiser, preços próprios de alguns produtos.
          Quem não tem tabela compra pelo preço do dia.
        </p>
        <UCheckbox v-model="showInactive" label="Mostrar as inativas" />
        <div class="grid gap-3 sm:grid-cols-2">
          <button
            v-for="t in data"
            :key="t.id"
            type="button"
            class="rounded-xl border border-default bg-default p-4 text-left transition hover:bg-elevated/60 disabled:cursor-default"
            :disabled="!canEdit"
            data-testid="price-table-card"
            @click="startEdit(t.id)"
          >
            <div class="flex items-start justify-between gap-2">
              <p class="font-semibold text-highlighted">
                {{ t.name }}
              </p>
              <UBadge v-if="!t.active" label="Inativa" color="neutral" variant="subtle" />
            </div>
            <p class="mt-1 text-sm text-muted">
              {{ priceTableDescription(t.adjustmentPercent, t.itemCount) }}
            </p>
            <p class="mt-2 text-xs text-muted">
              {{ t.customers }} {{ t.customers === 1 ? 'cliente' : 'clientes' }}
            </p>
          </button>
        </div>
        <p v-if="!data?.length && !pending" class="py-6 text-center text-sm text-muted">
          Nenhuma tabela de preço.
        </p>
      </div>
      <PricesPriceTableForm v-model:open="formOpen" :table="editing" @saved="refresh()" />
    </template>
  </UDashboardPanel>
</template>
