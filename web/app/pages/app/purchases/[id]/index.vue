<script setup lang="ts">
import type { PurchaseOrder } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'purchases.view' })
useHead({ title: 'Pedido de compra · CEASA Fruit' })

// Um pedido de compra: o que se pediu, o que chegou de cada produto (pelas
// entradas de mercadoria ligadas a ele) e o que falta. Daqui se recebe a
// mercadoria, se manda o pedido ao fornecedor (texto para WhatsApp) e se
// fecha o que não vai mais chegar.
const route = useRoute()
const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const id = Number(route.params.id)
const { data: order, refresh } = await useAsyncData(`purchase-${id}`, async () => {
  const { data, error } = await api.GET('/purchases/{id}', { params: { path: { id } } })
  if (error) throw createError({ statusCode: 404, statusMessage: 'Pedido não encontrado' })
  return data as PurchaseOrder
})
useLiveRefresh('purchases', refresh)
useLiveRefresh('stock', refresh)
const canEdit = computed(() => auth.can('purchases.edit'))
const canReceive = computed(() => auth.can('stock.edit'))
const isOpen = computed(() => order.value && (order.value.status === 'open' || order.value.status === 'partial'))

const unit = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const qty = (s: string, u: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${unit(u)}`
const day = (s: string) => formatDate(`${s}T12:00:00`)
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

// Texto para mandar ao fornecedor (WhatsApp, e-mail).
const company = (useRuntimeConfig().public.brand as { name?: string }).name ?? ''
async function copyText() {
  const o = order.value
  if (!o) return
  const lines = o.lines.map(l => `• ${qty(l.quantity, l.stockUnit)} ${l.product.name}${l.unitCost ? ` a ${money(l.unitCost)}` : ''}${l.notes ? ` (${l.notes})` : ''}`)
  const text = [
    `Pedido ${o.code}${company ? ` · ${company}` : ''}`,
    o.expectedOn ? `Entrega: ${day(o.expectedOn)}${o.unit.name ? ` no ${o.unit.name}` : ''}` : '',
    '',
    ...lines,
    o.notes ? `\n${o.notes}` : '',
  ].filter((x, i) => x !== '' || i === 2).join('\n')
  try {
    await navigator.clipboard.writeText(text)
    toast.add({ title: 'Pedido copiado', description: 'Cole no WhatsApp ou no e-mail do fornecedor.', color: 'success' })
  }
  catch {
    toast.add({ title: 'Não foi possível copiar', color: 'error' })
  }
}

// Fechar com pendência ou cancelar.
const closing = ref<'close' | 'cancel' | null>(null)
const reason = ref('')
const busy = ref(false)
const error = ref('')
async function confirmClose() {
  const o = order.value
  if (!o || !closing.value) return
  if (!reason.value.trim()) return void (error.value = 'Escreva o motivo')
  busy.value = true
  error.value = ''
  const res = await api.POST('/purchases/{id}/close', { params: { path: { id } }, body: { reason: reason.value.trim(), cancel: closing.value === 'cancel', version: o.version } })
  busy.value = false
  if (res.error) return void (error.value = apiErrorMessage(res.error))
  toast.add({ title: closing.value === 'cancel' ? 'Pedido cancelado' : 'Pedido fechado com o que faltou', color: 'success' })
  closing.value = null
  reason.value = ''
  order.value = res.data as PurchaseOrder
}
async function reopen() {
  const o = order.value
  if (!o) return
  const res = await api.POST('/purchases/{id}/reopen', { params: { path: { id } }, body: { version: o.version } })
  if (res.error) return void toast.add({ title: apiErrorMessage(res.error), color: 'error' })
  order.value = res.data as PurchaseOrder
  toast.add({ title: 'Pedido reaberto', color: 'success' })
}
</script>

<template>
  <UDashboardPanel id="purchase">
    <template #header>
      <AppNavbar :title="order ? `Pedido ${order.code}` : 'Pedido'">
        <template #right>
          <UButton v-if="order" label="Copiar para o fornecedor" icon="i-lucide-copy" color="neutral" variant="outline" class="hidden sm:inline-flex" data-testid="po-copy" @click="copyText" />
          <UButton v-if="isOpen && canReceive" label="Receber" icon="i-lucide-package-plus" :to="`/app/stock/entries/new?pedido=${id}`" data-testid="po-receive" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div v-if="order" class="mx-auto w-full max-w-5xl space-y-5">
        <UPageCard variant="subtle">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <p class="text-lg font-bold text-highlighted">
                {{ order.supplier.name }}
              </p>
              <p class="text-sm text-muted">
                {{ purchaseModeLabels[order.purchaseMode] }}{{ order.consignmentCommission ? ` ${Number(order.consignmentCommission).toLocaleString('pt-BR')}%` : '' }} · recebe no {{ order.unit.name }}
                · feito {{ formatDateTime(order.createdAt) }}<template v-if="order.createdBy">
                  por {{ order.createdBy }}
                </template>
              </p>
              <p v-if="order.expectedOn" class="text-sm" :class="order.late ? 'font-semibold text-error' : 'text-default'">
                {{ order.late ? 'Atrasado: a entrega era' : 'Entrega prevista' }} {{ day(order.expectedOn) }}
              </p>
              <p v-if="order.notes" class="mt-1 text-sm text-default">
                {{ order.notes }}
              </p>
            </div>
            <div class="flex flex-col items-end gap-1">
              <UBadge :label="purchaseStatusLabels[order.status]" :color="purchaseStatusColors[order.status]" variant="subtle" size="lg" data-testid="po-status" />
              <span v-if="Number(order.total)" class="text-sm text-muted">Total combinado {{ money(order.total) }}</span>
            </div>
          </div>
          <UAlert
            v-if="order.closedReason"
            class="mt-3"
            :color="order.status === 'cancelled' ? 'neutral' : 'warning'"
            variant="subtle"
            :icon="order.status === 'cancelled' ? 'i-lucide-ban' : 'i-lucide-archive'"
            :title="order.status === 'cancelled' ? 'Cancelado' : 'Fechado com o que faltou'"
            :description="`${order.closedReason} · ${formatDateTime(order.closedAt!)}`"
          />
        </UPageCard>

        <UPageCard title="Produtos">
          <div class="overflow-x-auto">
            <table class="w-full table-fixed text-sm" data-testid="po-lines">
              <thead>
                <tr class="text-left text-xs text-muted">
                  <th class="py-1 font-normal">
                    Produto
                  </th>
                  <th class="w-16 py-1 text-right font-normal sm:w-24">
                    Pedido
                  </th>
                  <th class="w-16 py-1 text-right font-normal sm:w-24">
                    Chegou
                  </th>
                  <th class="w-16 py-1 text-right font-normal sm:w-24">
                    Falta
                  </th>
                  <th class="hidden w-28 py-1 text-right font-normal sm:table-cell">
                    Custo
                  </th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="l in order.lines" :key="l.id" class="border-t border-default">
                  <td class="py-2">
                    <span class="font-medium text-highlighted">{{ l.product.name }}</span>
                    <span v-if="l.notes" class="block text-xs text-muted">{{ l.notes }}</span>
                  </td>
                  <td class="py-2 text-right text-default">
                    {{ qty(l.quantity, l.stockUnit) }}
                  </td>
                  <td class="py-2 text-right" :class="Number(l.received) ? 'text-success' : 'text-muted'">
                    {{ qty(l.received, l.stockUnit) }}
                  </td>
                  <td class="py-2 text-right font-semibold" :class="Number(l.pending) ? (isOpen ? 'text-warning' : 'text-muted') : 'text-muted'" data-testid="po-pending">
                    {{ Number(l.pending) ? qty(l.pending, l.stockUnit) : '—' }}
                  </td>
                  <td class="hidden py-2 text-right text-muted sm:table-cell">
                    {{ l.unitCost ? money(l.unitCost) : '—' }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </UPageCard>

        <UPageCard v-if="order.entries.length" title="Entradas deste pedido" description="Cada vez que a mercadoria chegou.">
          <ul class="divide-y divide-default text-sm">
            <li v-for="e in order.entries" :key="e.id">
              <NuxtLink :to="`/app/stock/entries/${e.id}`" class="flex flex-wrap justify-between gap-2 py-2 hover:bg-elevated/40">
                <span class="text-default">{{ day(e.receivedOn) }} · {{ e.lots }} {{ e.lots === 1 ? 'lote' : 'lotes' }}<template v-if="e.documentNumber"> · NF {{ e.documentNumber }}</template></span>
                <span class="text-muted">{{ e.createdBy ?? 'Sistema' }}</span>
              </NuxtLink>
            </li>
          </ul>
        </UPageCard>

        <div class="flex flex-wrap gap-2">
          <UButton label="Copiar para o fornecedor" icon="i-lucide-copy" color="neutral" variant="outline" class="sm:hidden" @click="copyText" />
          <template v-if="canEdit">
            <UButton v-if="order.editable" label="Alterar" icon="i-lucide-pencil" color="neutral" variant="outline" :to="`/app/purchases/${id}/edit`" />
            <UButton v-if="order.status === 'partial'" label="Fechar com o que faltou" icon="i-lucide-archive" color="warning" variant="outline" data-testid="po-close" @click="closing = 'close'" />
            <UButton v-if="order.status === 'open'" label="Cancelar pedido" icon="i-lucide-ban" color="error" variant="outline" data-testid="po-cancel" @click="closing = 'cancel'" />
            <UButton v-if="order.status === 'closed'" label="Reabrir" icon="i-lucide-undo-2" color="neutral" variant="ghost" @click="reopen" />
          </template>
          <AuditHistoryButton entity-type="purchase_order" :entity-id="order.id" :title="`Pedido ${order.code}`" />
        </div>

        <div v-if="closing" class="space-y-3 rounded-xl border border-default p-4">
          <p class="font-medium text-highlighted">
            {{ closing === 'cancel' ? 'Por que o pedido foi cancelado?' : 'Por que o resto não vai chegar?' }}
          </p>
          <p v-if="closing === 'close'" class="text-sm text-muted">
            O que faltou deixa de contar como "a chegar" na reposição. O que já chegou continua no estoque.
          </p>
          <UInput v-model="reason" :placeholder="closing === 'cancel' ? 'Ex.: pedi errado' : 'Ex.: o fornecedor não tinha mais'" maxlength="300" class="w-full" autofocus data-testid="po-reason" />
          <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
          <div class="flex justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="closing = null" />
            <UButton :label="closing === 'cancel' ? 'Cancelar pedido' : 'Fechar pedido'" :color="closing === 'cancel' ? 'error' : 'warning'" :loading="busy" data-testid="po-close-confirm" @click="confirmClose" />
          </div>
        </div>
      </div>
    </template>
  </UDashboardPanel>
</template>
