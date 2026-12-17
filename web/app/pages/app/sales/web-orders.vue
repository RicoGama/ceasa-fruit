<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Pedidos do site · CEASA Fruit' })

type WebOrder = components['schemas']['WebOrder']

// Pedidos que os clientes mandam pela área do cliente. Confirmar = lançar a
// venda (já preenchida com o pedido); recusar = dizer o motivo ao cliente.
const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const route = useRoute()
const router = useRouter()
const canEdit = computed(() => auth.can('sales.edit'))

type Filter = 'pending' | 'accepted' | 'rejected' | 'cancelled' | 'all'
const status = ref<Filter>('pending')
const { data, refresh, pending: loading } = await useAsyncData('web-orders-list', async () => {
  const { data } = await api.GET('/web-orders', { params: { query: { status: status.value === 'all' ? undefined : status.value } } })
  return (data ?? { items: [], pending: 0 }) as { items: WebOrder[], pending: number }
}, { watch: [status] })
useLiveRefresh('web_orders', refresh)

const statusLabels = { pending: 'Aguardando', accepted: 'Confirmado', rejected: 'Recusado', cancelled: 'Cancelado pelo cliente' } as const
const statusColors = { pending: 'warning', accepted: 'success', rejected: 'error', cancelled: 'neutral' } as const
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const qty = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const day = (s: string) => formatDate(`${s}T12:00:00`)

// --- Detalhe ---------------------------------------------------------------------------
const open = ref(false)
const order = ref<WebOrder | null>(null)
async function show(id: number) {
  const { data } = await api.GET('/web-orders/{id}', { params: { path: { id } } })
  order.value = (data ?? null) as WebOrder | null
  open.value = !!data
}
watch(() => route.query.pedido, (v) => { const n = Number(v); if (n) show(n) }, { immediate: true })
watch(open, (v) => { if (!v && route.query.pedido) router.replace({ query: { ...route.query, pedido: undefined } }) })
useRealtime('web_orders', (ev) => { if (open.value && ev.id && ev.id === order.value?.id) show(ev.id) })

// --- Recusar -------------------------------------------------------------------------
const rejectOpen = ref(false)
const reason = ref('')
const rejecting = ref(false)
async function reject() {
  const o = order.value
  if (!o) return
  if (reason.value.trim().length < 3) return void toast.add({ title: 'Escreva o motivo para o cliente', color: 'error' })
  rejecting.value = true
  const { data, error } = await api.POST('/web-orders/{id}/reject', { params: { path: { id: o.id } }, body: { reason: reason.value.trim() } })
  rejecting.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  order.value = data as WebOrder
  rejectOpen.value = false
  reason.value = ''
  toast.add({ title: 'Pedido recusado', description: 'O cliente recebe um e-mail com o motivo.', color: 'success' })
}
</script>

<template>
  <UDashboardPanel id="web-orders">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-4">
        <UPageCard>
          <UTabs
            v-model="status"
            :items="[
              { label: 'Aguardando', value: 'pending', badge: data?.pending ? { label: String(data.pending), color: 'warning', variant: 'solid' } : undefined },
              { label: 'Confirmados', value: 'accepted' }, { label: 'Recusados', value: 'rejected' },
              { label: 'Cancelados', value: 'cancelled' }, { label: 'Todos', value: 'all' },
            ]"
            :content="false"
            size="sm"
            class="w-full overflow-x-auto sm:w-fit"
          />
          <ul v-if="data?.items.length" class="mt-3 divide-y divide-default">
            <li v-for="o in data.items" :key="o.id">
              <button type="button" class="flex w-full flex-wrap items-center gap-x-4 gap-y-1 py-3 text-left" data-testid="web-order-row" @click="show(o.id)">
                <div class="w-28 shrink-0">
                  <p class="font-medium text-highlighted">
                    nº {{ o.id }}
                  </p>
                  <p class="text-xs text-muted">
                    {{ formatDateTime(o.createdAt) }}
                  </p>
                </div>
                <div class="min-w-0 flex-1">
                  <p class="truncate font-medium text-highlighted">
                    {{ o.customerName }}<span v-if="o.store" class="font-normal text-muted"> · Loja {{ o.store.name }}</span>
                  </p>
                  <p class="truncate text-xs text-muted">
                    {{ o.itemCount === 1 ? '1 item' : `${o.itemCount} itens` }} · {{ deliveryModeLabels[o.deliveryMode] }} {{ day(o.desiredDate) }}<template v-if="o.accountName">
                      · por {{ o.accountName }}
                    </template>
                  </p>
                </div>
                <UBadge v-if="o.cashOnly" label="Só à vista" color="error" variant="subtle" icon="i-lucide-wallet" />
                <UBadge v-if="o.unpricedCount && o.status === 'pending'" :label="`${o.unpricedCount} a confirmar`" color="info" variant="subtle" />
                <UBadge :label="o.status === 'accepted' && o.saleNumber ? `Venda nº ${o.saleNumber}` : statusLabels[o.status]" :color="statusColors[o.status]" variant="subtle" />
                <span class="w-28 text-right font-semibold text-highlighted">{{ money(o.estimatedTotal) }}<span v-if="o.unpricedCount" class="text-muted">+</span></span>
              </button>
            </li>
          </ul>
          <p v-else-if="!loading" class="mt-6 text-center text-sm text-muted">
            {{ status === 'pending' ? 'Nenhum pedido aguardando.' : 'Nenhum pedido.' }}
          </p>
        </UPageCard>
      </div>

      <USlideover v-model:open="open" :title="order ? `Pedido do site nº ${order.id}` : 'Pedido'" :ui="{ content: 'sm:max-w-xl' }">
        <template #body>
          <div v-if="order" class="space-y-4" data-testid="web-order-panel">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div>
                <p class="text-lg font-bold text-highlighted">
                  {{ order.customerName }}
                </p>
                <p v-if="order.store" class="text-sm font-medium text-highlighted" data-testid="web-order-store">
                  Para a loja {{ order.store.name }} (código {{ order.store.code }})
                </p>
                <p class="text-sm text-muted">
                  Enviado {{ formatDateTime(order.createdAt) }}<template v-if="order.accountName">
                    por {{ order.accountName }}
                  </template>
                </p>
                <p class="text-sm text-muted">
                  {{ deliveryModeLabels[order.deliveryMode] }} em {{ day(order.desiredDate) }}
                </p>
              </div>
              <UBadge :label="statusLabels[order.status]" :color="statusColors[order.status]" variant="subtle" size="lg" />
            </div>
            <UAlert
              v-if="order.cashOnly"
              color="error"
              variant="subtle"
              icon="i-lucide-wallet"
              :title="`Só à vista: o cliente tem ${money(order.customerOverdue ?? '0')} vencido`"
              description="Venda a prazo para este cliente precisa da liberação do gerente."
              data-testid="web-order-cash-only"
            />
            <UAlert v-if="order.notes" color="neutral" variant="subtle" icon="i-lucide-message-square" :title="order.notes" />
            <UAlert v-if="order.status === 'rejected'" color="error" variant="subtle" :title="`Recusado: ${order.rejectReason}`" :description="order.decidedBy ? `Por ${order.decidedBy}` : undefined" />
            <UAlert v-if="order.status === 'accepted'" color="success" variant="subtle" :title="`Virou a venda nº ${order.saleNumber}`" :description="order.decidedBy ? `Confirmado por ${order.decidedBy}` : undefined">
              <template #actions>
                <UButton label="Abrir a venda" size="xs" color="success" variant="outline" :to="`/app/sales?venda=${order.saleId}`" />
              </template>
            </UAlert>

            <ul class="divide-y divide-default rounded-xl border border-default" data-testid="web-order-items">
              <li v-for="(it, i) in order.items" :key="i" class="flex items-baseline justify-between gap-3 p-3 text-sm">
                <div class="min-w-0">
                  <p class="font-medium text-highlighted">
                    {{ it.productName }} <UBadge v-if="it.line === 'select'" label="Faisão Select" color="success" variant="subtle" size="sm" class="ml-1 align-middle" />
                  </p>
                  <p class="text-xs text-muted">
                    {{ qty(it.quantity) }} {{ it.unitLabel }}<template v-if="it.quotedPrice">
                      × {{ money(it.quotedPrice) }} (o que o cliente viu)
                    </template>
                  </p>
                </div>
                <span v-if="it.quotedPrice" class="font-medium">{{ money(String(Number(it.quotedPrice) * Number(it.quantity))) }}</span>
                <UBadge v-else label="preço a confirmar" color="info" variant="subtle" size="sm" />
              </li>
            </ul>
            <p class="text-right text-sm">
              <span class="text-muted">Total estimado:</span>
              <span class="ml-1 font-bold text-highlighted">{{ money(order.estimatedTotal) }}</span>
              <span v-if="order.unpricedCount" class="text-muted"> + itens a confirmar</span>
            </p>

            <div v-if="order.status === 'pending' && canEdit" class="flex flex-wrap justify-end gap-2">
              <UButton label="Recusar" color="error" variant="outline" icon="i-lucide-x" data-testid="web-order-reject" @click="rejectOpen = true" />
              <UButton label="Confirmar e lançar a venda" icon="i-lucide-check" :to="`/app/sales/new?pedidoSite=${order.id}`" data-testid="web-order-accept" />
            </div>
            <AuditHistoryButton entity-type="web_order" :entity-id="order.id" :title="`Pedido do site nº ${order.id}`" />
          </div>
        </template>
      </USlideover>

      <UModal v-model:open="rejectOpen" title="Recusar o pedido" description="O cliente vê o motivo na área do cliente e recebe por e-mail.">
        <template #body>
          <UFormField label="Motivo">
            <UTextarea v-model="reason" :rows="3" class="w-full" placeholder="Ex.: sem banana hoje; podemos mandar amanhã" data-testid="web-order-reason" />
          </UFormField>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="rejectOpen = false" />
            <UButton label="Recusar pedido" color="error" :loading="rejecting" data-testid="web-order-reject-confirm" @click="reject" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
