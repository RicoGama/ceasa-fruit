<script setup lang="ts">
import type { PalletBalance, PalletMovement } from '~/types'
import type { PalletPreset } from '~/components/stock/PalletDialog.vue'

definePageMeta({ layout: 'dashboard', permission: 'stock.view' })
useHead({ title: 'Pallets · CEASA Fruit' })

// Controle de pallets (api/internal/pallet; resposta 1.12 do box): quantos
// pallets nossos estão com cada cliente e quantos devemos a cada fornecedor.
// Clicar num nome mostra só as movimentações dele. Lançamento errado é
// cancelado, nunca apagado.

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('stock.edit'))

const party = ref<{ id: number, name: string } | null>(null)
const { data: balances, refresh: refreshBalances } = await useAsyncData('pallet-balances', async () => {
  const { data } = await api.GET('/pallets/balances')
  return data ?? { items: [], withCustomers: 0, owedSuppliers: 0 }
})
const { data: movements, refresh: refreshMovements, pending } = await useAsyncData('pallet-movements', async () => {
  const { data } = await api.GET('/pallets/movements', { params: { query: { partyId: party.value?.id, limit: 100 } } })
  return (data?.items ?? []) as PalletMovement[]
}, { watch: [party] })
const refresh = () => Promise.all([refreshBalances(), refreshMovements()])
useLiveRefresh('pallets', refresh)

const items = computed(() => (balances.value?.items ?? []) as PalletBalance[])
const customers = computed(() => items.value.filter(b => b.withCustomer !== 0))
const suppliers = computed(() => items.value.filter(b => b.owedSupplier !== 0))
const date = (s: string) => formatDate(`${s}T12:00:00`)
const plural = (n: number) => `${n} ${Math.abs(n) === 1 ? 'pallet' : 'pallets'}`

// --- Lançar -------------------------------------------------------------------------------
const dialogOpen = ref(false)
const preset = ref<PalletPreset | null>(null)
function startNew(kind?: PalletPreset['kind'], p?: { id: number, name: string }) {
  preset.value = { kind, party: p ?? null }
  dialogOpen.value = true
}

// --- Cancelar -----------------------------------------------------------------------------
const cancelling = ref<number | null>(null)
const reason = ref('')
async function cancel(m: PalletMovement) {
  if (cancelling.value !== m.id) {
    cancelling.value = m.id
    reason.value = ''
    return
  }
  const { error } = await api.POST('/pallets/movements/{id}/cancel', { params: { path: { id: m.id } }, body: { reason: reason.value.trim() } })
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  cancelling.value = null
  toast.add({ title: 'Lançamento cancelado', color: 'success' })
  refresh()
}
</script>

<template>
  <UDashboardPanel id="pallets">
    <template #header>
      <AppNavbar>
        <template v-if="canEdit" #right>
          <UButton label="Lançar pallets" icon="i-lucide-plus" data-testid="pallet-new" @click="startNew()" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-5">
        <div class="grid grid-cols-2 gap-3">
          <div class="rounded-xl border border-default bg-default p-3">
            <p class="text-xs font-medium text-muted">
              Com clientes
            </p>
            <p class="text-lg font-bold" :class="balances?.withCustomers ? 'text-warning' : 'text-highlighted'" data-testid="pallets-with-customers">
              {{ plural(balances?.withCustomers ?? 0) }}
            </p>
          </div>
          <div class="rounded-xl border border-default bg-default p-3">
            <p class="text-xs font-medium text-muted">
              Devemos a fornecedores
            </p>
            <p class="text-lg font-bold text-highlighted" data-testid="pallets-owed-suppliers">
              {{ plural(balances?.owedSuppliers ?? 0) }}
            </p>
          </div>
        </div>

        <div class="grid gap-5 lg:grid-cols-2">
          <UPageCard title="Clientes" description="Pallets nossos que estão com o cliente" variant="subtle">
            <p v-if="!customers.length" class="text-sm text-muted">
              Nenhum cliente com pallet.
            </p>
            <ul v-else class="divide-y divide-default" data-testid="pallet-customers">
              <li v-for="b in customers" :key="b.partyId" class="flex flex-wrap items-center gap-2 py-2">
                <button type="button" class="min-w-0 flex-1 truncate text-left text-sm font-medium text-highlighted hover:underline" @click="party = { id: b.partyId, name: b.partyName }">
                  {{ b.partyName }}
                </button>
                <span class="hidden text-xs text-muted sm:inline">desde {{ date(b.lastMovementOn) }}</span>
                <UBadge :label="plural(b.withCustomer)" :color="b.withCustomer > 0 ? 'warning' : 'error'" variant="subtle" />
                <UButton v-if="canEdit" label="Voltou" size="xs" color="success" variant="outline" @click="startNew('returned', { id: b.partyId, name: b.partyName })" />
              </li>
            </ul>
          </UPageCard>
          <UPageCard title="Fornecedores" description="Pallets que devemos devolver" variant="subtle">
            <p v-if="!suppliers.length" class="text-sm text-muted">
              Nada a devolver.
            </p>
            <ul v-else class="divide-y divide-default" data-testid="pallet-suppliers">
              <li v-for="b in suppliers" :key="b.partyId" class="flex flex-wrap items-center gap-2 py-2">
                <button type="button" class="min-w-0 flex-1 truncate text-left text-sm font-medium text-highlighted hover:underline" @click="party = { id: b.partyId, name: b.partyName }">
                  {{ b.partyName }}
                </button>
                <UBadge :label="plural(b.owedSupplier)" color="info" variant="subtle" />
                <UButton v-if="canEdit" label="Devolvemos" size="xs" color="neutral" variant="outline" @click="startNew('given_back', { id: b.partyId, name: b.partyName })" />
              </li>
            </ul>
          </UPageCard>
        </div>

        <UPageCard variant="subtle">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <p class="font-semibold text-highlighted">
              {{ party ? `Movimentações de ${party.name}` : 'Últimas movimentações' }}
            </p>
            <UButton v-if="party" label="Ver todas" size="sm" color="neutral" variant="ghost" icon="i-lucide-x" @click="party = null" />
          </div>
          <p v-if="!pending && !movements?.length" class="text-sm text-muted">
            Nenhuma movimentação.
          </p>
          <ul v-else class="divide-y divide-default" data-testid="pallet-movements">
            <li v-for="m in movements" :key="m.id" class="py-2">
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span class="w-20 shrink-0 text-sm text-muted">{{ date(m.occurredOn) }}</span>
                <span class="min-w-0 flex-1 text-sm" :class="m.cancelledAt ? 'text-muted line-through' : 'text-default'">
                  <span class="font-medium text-highlighted">{{ m.partyName }}</span>
                  · {{ palletKindLabels[m.kind].toLowerCase() }}
                  <template v-if="m.saleNumber"> · venda nº {{ m.saleNumber }}</template>
                </span>
                <UBadge :label="plural(m.quantity)" :color="m.cancelledAt ? 'neutral' : palletKindColors[m.kind]" variant="subtle" />
                <UButton v-if="canEdit && !m.cancelledAt" label="Cancelar" size="xs" color="warning" variant="ghost" @click="cancel(m)" />
              </div>
              <p class="text-xs text-muted sm:pl-23">
                por {{ m.createdBy ?? 'Sistema' }}<template v-if="m.notes">
                  · {{ m.notes }}
                </template><template v-if="m.cancelledAt">
                  · cancelado por {{ m.cancelledBy }}: {{ m.cancelReason }}
                </template>
              </p>
              <div v-if="cancelling === m.id" class="mt-2 flex gap-2">
                <UInput v-model="reason" placeholder="Motivo do cancelamento" size="sm" class="flex-1" autofocus />
                <UButton label="Cancelar lançamento" size="sm" color="warning" :disabled="reason.trim().length < 3" @click="cancel(m)" />
                <UButton label="Voltar" size="sm" color="neutral" variant="ghost" @click="cancelling = null" />
              </div>
            </li>
          </ul>
        </UPageCard>
      </div>

      <StockPalletDialog v-model:open="dialogOpen" :preset="preset" @saved="refresh" />
    </template>
  </UDashboardPanel>
</template>
