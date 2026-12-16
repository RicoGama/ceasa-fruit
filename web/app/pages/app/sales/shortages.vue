<script setup lang="ts">
import type { Shortage } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Pedidos com falta · CEASA Fruit' })

// Pedidos confirmados que o estoque livre não cobre. O saldo livre (sem os
// lotes em avaliação) vai para os pedidos na ordem da entrega; o que passa
// é a falta. O comercial decide: trocar o produto ou reduzir (alterar o
// pedido) ou aguardar a reposição. Chegou mercadoria, o pedido sai da lista.
const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('sales.edit'))
const { state, reload } = useShortages()
const tab = ref<'pending' | 'waiting'>('pending')
const shown = computed(() => state.value.items.filter(s => (tab.value === 'waiting') === s.waiting))
const waitingCount = computed(() => state.value.items.filter(s => s.waiting).length)

const unit = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const qty = (s: string, u: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${unit(u)}`
const day = (s: string) => formatDate(`${s}T12:00:00`)

const waitFor = ref<Shortage | null>(null)
const note = ref('')
const busy = ref(false)
function startWait(s: Shortage) {
  waitFor.value = s
  note.value = ''
}
async function confirmWait() {
  const s = waitFor.value
  if (!s) return
  busy.value = true
  const { error } = await api.POST('/stock/shortages/{id}/wait', { params: { path: { id: s.saleId } }, body: { note: note.value.trim() || undefined } })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  waitFor.value = null
  toast.add({ title: `Pedido nº ${s.saleNumber} aguardando reposição`, color: 'success' })
  await reload()
}
async function undoWait(s: Shortage) {
  const { error } = await api.DELETE('/stock/shortages/{id}/wait', { params: { path: { id: s.saleId } } })
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  await reload()
}
</script>

<template>
  <UDashboardPanel id="sales-shortages">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-4">
        <p class="text-sm text-muted">
          Pedidos confirmados que o estoque livre não cobre. O estoque vai primeiro para quem recebe antes; lotes em avaliação não contam.
          Para resolver: altere o pedido (troque o produto ou reduza a quantidade) ou decida aguardar a reposição. Quando a mercadoria chega, o pedido sai da lista sozinho.
        </p>
        <UTabs
          v-model="tab"
          :items="[{ label: `A decidir (${state.pending})`, value: 'pending' }, { label: `Aguardando reposição (${waitingCount})`, value: 'waiting' }]"
          :content="false"
          size="sm"
          class="w-full sm:w-fit"
        />

        <ul class="space-y-3" data-testid="shortage-list">
          <li v-for="s in shown" :key="s.saleId" class="rounded-xl border border-default bg-default p-4" data-testid="shortage">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="font-semibold text-highlighted">
                  <NuxtLink :to="`/app/sales?venda=${s.saleId}`" class="hover:underline">Pedido nº {{ s.saleNumber }}</NuxtLink>
                  · {{ s.customer?.name ?? 'Consumidor' }}
                </p>
                <p class="text-xs text-muted">
                  <template v-if="s.deliveryDate">
                    Entrega {{ day(s.deliveryDate) }}
                  </template>
                  <template v-else>
                    Sem data de entrega
                  </template>
                  · vendido {{ formatDateTime(s.soldAt) }}<template v-if="state.items.some(x => x.unit.id !== s.unit.id)">
                    · {{ s.unit.name }}
                  </template>
                </p>
                <p v-if="s.waiting" class="mt-1 text-xs text-info">
                  Aguardando reposição desde {{ formatDateTime(s.waitingSince!) }}<template v-if="s.waitingBy">
                    · {{ s.waitingBy }}
                  </template><template v-if="s.waitingNote">
                    · {{ s.waitingNote }}
                  </template>
                </p>
              </div>
              <div v-if="canEdit" class="flex flex-wrap gap-2">
                <UButton label="Alterar pedido" icon="i-lucide-pencil" size="sm" color="neutral" variant="outline" :to="`/app/sales/${s.saleId}`" />
                <UButton v-if="!s.waiting" label="Aguardar reposição" icon="i-lucide-clock" size="sm" color="neutral" variant="ghost" data-testid="shortage-wait" @click="startWait(s)" />
                <UButton v-else label="Voltar para decidir" icon="i-lucide-undo-2" size="sm" color="neutral" variant="ghost" @click="undoWait(s)" />
              </div>
            </div>
            <table class="mt-3 w-full table-fixed text-sm">
              <thead>
                <tr class="text-left text-xs text-muted">
                  <th class="py-1 font-normal">
                    Produto
                  </th>
                  <th class="w-20 py-1 text-right font-normal sm:w-24">
                    Pedido
                  </th>
                  <th class="w-20 py-1 text-right font-normal sm:w-24">
                    Falta
                  </th>
                  <th class="hidden w-28 py-1 text-right font-normal sm:table-cell">
                    Livre no box
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="it in s.items" :key="`${it.product.id}-${it.line}`" class="border-t border-default">
                  <td class="py-1.5 text-default">
                    {{ it.product.name }}
                    <UBadge v-if="it.line === 'select'" label="Select" color="primary" variant="solid" size="sm" />
                  </td>
                  <td class="py-1.5 text-right text-muted">
                    {{ qty(it.ordered, it.stockUnit) }}
                  </td>
                  <td class="py-1.5 text-right font-semibold text-error" data-testid="shortage-short">
                    {{ qty(it.short, it.stockUnit) }}
                  </td>
                  <td class="hidden py-1.5 text-right text-muted sm:table-cell">
                    {{ qty(it.free, it.stockUnit) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </li>
        </ul>
        <p v-if="state.loaded && !shown.length" class="py-8 text-center text-sm text-muted">
          {{ tab === 'pending' ? 'Nenhum pedido com falta. O estoque cobre todos os pedidos confirmados.' : 'Nenhum pedido aguardando reposição.' }}
        </p>
      </div>

      <UModal :open="!!waitFor" :title="`Aguardar reposição · pedido nº ${waitFor?.saleNumber ?? ''}`" @update:open="v => { if (!v) waitFor = null }">
        <template #body>
          <UFormField label="Observação (opcional)">
            <UInput v-model="note" placeholder="Ex.: o fornecedor entrega amanhã cedo" maxlength="300" class="w-full" autofocus data-testid="shortage-note" />
          </UFormField>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="waitFor = null" />
            <UButton label="Aguardar reposição" icon="i-lucide-clock" :loading="busy" data-testid="shortage-wait-confirm" @click="confirmWait" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
