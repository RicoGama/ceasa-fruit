<script setup lang="ts">
import type { PurchaseSuggestion } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'purchases.view' })
useHead({ title: 'Reposição · CEASA Fruit' })

// Quanto pedir de cada produto no box: o giro (o que saiu por dia nos
// últimos dias) vezes os dias a cobrir, mais o que já está vendido e não
// saiu, menos o saldo livre e o que já foi pedido e não chegou. Marque o que
// vai pedir, ajuste a quantidade e o fornecedor: sai um pedido por fornecedor.
const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const boxes = useUnits()
const unitId = ref<number | undefined>(boxes.current.value ?? undefined)
watch(boxes.current, (v) => { if (!unitId.value) unitId.value = v ?? undefined })
const days = ref(2)
const lookback = ref(14)
const onlyNeeded = ref(true)

interface Row extends PurchaseSuggestion { pick: boolean, qty: number | null, supplierId: number | null }
const rows = ref<Row[]>([])
const loading = ref(false)
async function load() {
  loading.value = true
  const { data } = await api.GET('/purchases/replenishment', { params: { query: { unitId: unitId.value, days: days.value, lookback: lookback.value } } })
  loading.value = false
  rows.value = ((data?.items ?? []) as PurchaseSuggestion[]).map(s => ({
    ...s, pick: Number(s.suggested) > 0, qty: Number(s.suggested) || null, supplierId: s.supplier?.id ?? null,
  }))
}
watch([unitId, days, lookback], load, { immediate: true })

const shown = computed(() => rows.value.filter(r => !onlyNeeded.value || Number(r.suggested) > 0 || r.pick))
const picked = computed(() => rows.value.filter(r => r.pick && r.qty && r.qty > 0))
const bySupplier = computed(() => {
  const m = new Map<number, Row[]>()
  for (const r of picked.value) if (r.supplierId) m.set(r.supplierId, [...(m.get(r.supplierId) ?? []), r])
  return m
})
const withoutSupplier = computed(() => picked.value.filter(r => !r.supplierId).length)

const unit = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const num = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 1 })

const creating = ref(false)
async function createOrders() {
  if (!picked.value.length) return
  if (withoutSupplier.value) return void toast.add({ title: 'Escolha o fornecedor de todos os produtos marcados', color: 'error' })
  creating.value = true
  const made: string[] = []
  for (const [supplierId, list] of bySupplier.value) {
    const { data, error } = await api.POST('/purchases', {
      body: { supplierId, unitId: unitId.value, lines: list.map(r => ({ productId: r.product.id, quantity: String(r.qty) })) },
    })
    if (error) {
      creating.value = false
      toast.add({ title: apiErrorMessage(error), color: 'error' })
      break
    }
    made.push(data.code)
  }
  creating.value = false
  if (!made.length) return
  toast.add({ title: made.length === 1 ? `Pedido ${made[0]} feito` : `${made.length} pedidos feitos: ${made.join(', ')}`, description: 'Confira a data de entrega e o custo combinado em cada um.', color: 'success' })
  await navigateTo('/app/purchases')
}
</script>

<template>
  <UDashboardPanel id="replenishment">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton
            v-if="auth.can('purchases.edit')"
            :label="bySupplier.size > 1 ? `Fazer ${bySupplier.size} pedidos` : 'Fazer pedido'"
            icon="i-lucide-check"
            :disabled="!picked.length"
            :loading="creating"
            data-testid="rep-create"
            @click="createOrders"
          />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-6xl space-y-4">
        <UPageCard variant="subtle">
          <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-end">
            <UFormField v-if="boxes.multi.value" label="Box">
              <USelect v-model="unitId" :items="boxes.items()" class="w-full sm:w-44" />
            </UFormField>
            <UFormField label="Cobrir quantos dias de venda">
              <UInputNumber v-model="days" :min="1" :max="30" :step="1" class="w-full sm:w-36" data-testid="rep-days" />
            </UFormField>
            <UFormField label="Giro medido nos últimos">
              <USelect v-model="lookback" :items="[{ label: '7 dias', value: 7 }, { label: '14 dias', value: 14 }, { label: '30 dias', value: 30 }]" class="w-full sm:w-36" />
            </UFormField>
            <UCheckbox v-model="onlyNeeded" label="Só o que precisa pedir" class="sm:mb-2" />
          </div>
          <p class="mt-3 text-xs text-muted">
            Sugestão = vendas por dia × {{ days }} {{ days === 1 ? 'dia' : 'dias' }} + vendido e ainda não separado − estoque livre − já pedido e não chegou. Lotes em avaliação não contam como estoque.
          </p>
        </UPageCard>

        <UPageCard>
          <div class="overflow-x-auto">
            <table class="w-full min-w-[54rem] table-fixed text-sm" data-testid="rep-table">
              <thead>
                <tr class="text-left text-xs text-muted">
                  <th class="w-8 py-1" />
                  <th class="py-1 font-normal">
                    Produto
                  </th>
                  <th class="w-20 py-1 text-right font-normal">
                    Sai por dia
                  </th>
                  <th class="w-20 py-1 text-right font-normal">
                    Livre
                  </th>
                  <th class="w-20 py-1 text-right font-normal">
                    Vendido
                  </th>
                  <th class="w-20 py-1 text-right font-normal">
                    A chegar
                  </th>
                  <th class="w-28 py-1 pl-3 font-normal">
                    Pedir
                  </th>
                  <th class="w-56 py-1 pl-2 font-normal">
                    Fornecedor
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="r in shown" :key="r.product.id" class="border-t border-default" data-testid="rep-row">
                  <td class="py-2">
                    <UCheckbox v-model="r.pick" :aria-label="`Pedir ${r.product.name}`" />
                  </td>
                  <td class="py-2">
                    <span class="font-medium text-highlighted">{{ r.product.name }}</span>
                    <span v-if="Number(r.suggested)" class="block text-xs text-warning">sugerido {{ num(r.suggested) }} {{ unit(r.stockUnit) }}</span>
                    <span v-else class="block text-xs text-muted">o estoque cobre</span>
                  </td>
                  <td class="py-2 text-right text-default">
                    {{ num(r.perDay) }}
                  </td>
                  <td class="py-2 text-right text-default">
                    {{ num(r.free) }}
                  </td>
                  <td class="py-2 text-right text-muted">
                    {{ num(r.reserved) }}
                  </td>
                  <td class="py-2 text-right text-muted">
                    {{ num(r.ordered) }}
                  </td>
                  <td class="py-2 pl-3">
                    <UInputNumber v-model="r.qty" :min="0" :step="1" size="sm" :format-options="{ maximumFractionDigits: 3 }" class="w-24" :aria-label="`Quantidade de ${r.product.name}`" @update:model-value="v => { if (v) r.pick = true }" />
                  </td>
                  <td class="py-2 pl-2">
                    <PartySelect v-model="r.supplierId" source="suppliers" :current="r.supplier" placeholder="Fornecedor" />
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-if="!shown.length && !loading" class="py-6 text-center text-sm text-muted">
            {{ onlyNeeded ? 'Nada a repor: o estoque e o que já foi pedido cobrem as vendas.' : 'Nenhum produto vendido no período.' }}
          </p>
          <p v-if="picked.length" class="mt-3 text-sm text-muted">
            {{ picked.length }} {{ picked.length === 1 ? 'produto marcado' : 'produtos marcados' }}<template v-if="bySupplier.size">
              · vira{{ bySupplier.size > 1 ? 'm' : '' }} {{ bySupplier.size }} {{ bySupplier.size === 1 ? 'pedido' : 'pedidos' }} (um por fornecedor)
            </template><template v-if="withoutSupplier">
              · <span class="text-error">{{ withoutSupplier }} sem fornecedor</span>
            </template>
          </p>
        </UPageCard>
      </div>
    </template>
  </UDashboardPanel>
</template>
