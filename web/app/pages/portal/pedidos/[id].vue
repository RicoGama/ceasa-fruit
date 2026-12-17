<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })

type WebOrder = components['schemas']['WebOrder']
const api = useApi()
const toast = useToast()
const route = useRoute()
const id = Number(route.params.id)
const { data: o, refresh } = await useAsyncData(`portal-order-${id}`, async () => {
  const { data } = await api.GET('/portal/orders/{id}', { params: { path: { id } } })
  return (data ?? null) as WebOrder | null
})
useHead({ title: () => `Cotação nº ${id} · Área do cliente` })
// Aguardando: confere de vez em quando se o box já respondeu.
let poll: ReturnType<typeof setInterval> | undefined
onMounted(() => { poll = setInterval(() => { if (o.value?.status === 'pending' && document.visibilityState === 'visible') refresh() }, 30_000) })
onBeforeUnmount(() => clearInterval(poll))

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const qty = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const day = (s: string) => formatDate(`${s}T12:00:00`)

const cancelOpen = ref(false)
const cancelling = ref(false)
async function cancel() {
  cancelling.value = true
  const { data, error } = await api.POST('/portal/orders/{id}/cancel', { params: { path: { id } } })
  cancelling.value = false
  cancelOpen.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  o.value = data as WebOrder
  toast.add({ title: 'Cotação cancelada', color: 'success' })
}
</script>

<template>
  <div class="mx-auto max-w-2xl space-y-5">
    <UButton label="Minhas cotações" icon="i-lucide-arrow-left" to="/portal/pedidos" color="neutral" variant="ghost" size="sm" class="-ml-2" />
    <UAlert v-if="!o" color="error" variant="subtle" title="Pedido não encontrado" />
    <template v-else>
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-2xl font-bold text-highlighted">
            Cotação nº {{ o.id }}
          </h1>
          <p class="text-sm text-muted">
            Enviada {{ formatDateTime(o.createdAt) }}<template v-if="o.store">
              · Loja {{ o.store.name }}
            </template> · {{ deliveryModeLabels[o.deliveryMode] }} {{ day(o.desiredDate) }}
          </p>
        </div>
        <UBadge :label="webOrderStatusLabels[o.status]" :color="webOrderStatusColors[o.status]" variant="subtle" size="lg" data-testid="portal-order-status" />
      </div>

      <UAlert v-if="o.status === 'pending'" color="warning" variant="subtle" icon="i-lucide-clock" title="Aguardando o comercial" description="Os preços, o estoque e o pagamento são confirmados pelo comercial; confirmada, a cotação vira pedido. Você recebe um e-mail com a resposta." />
      <UAlert v-if="o.cashOnly" color="warning" variant="subtle" icon="i-lucide-wallet" title="Pagamento à vista" description="Há parcelas vencidas na sua conta: esta cotação só pode ser paga à vista." />
      <UAlert v-if="o.status === 'rejected'" color="error" variant="subtle" icon="i-lucide-circle-x" title="Não pôde ser atendido" :description="o.rejectReason ?? undefined" data-testid="portal-order-reason" />
      <UAlert v-if="o.status === 'accepted'" color="success" variant="subtle" icon="i-lucide-circle-check" :title="`Confirmado: virou a compra nº ${o.saleNumber}`" description="Os preços e o pagamento combinados estão na compra.">
        <template #actions>
          <UButton label="Ver a compra" size="xs" color="success" variant="outline" :to="`/portal/compras/${o.saleId}`" data-testid="portal-order-purchase" />
        </template>
      </UAlert>
      <UAlert v-if="o.notes" color="neutral" variant="subtle" icon="i-lucide-message-square" :title="o.notes" />

      <UPageCard variant="subtle" title="Itens">
        <ul class="divide-y divide-default">
          <li v-for="(it, i) in o.items" :key="i" class="flex items-baseline justify-between gap-3 py-2 text-sm">
            <div class="min-w-0">
              <p class="font-medium text-highlighted">
                {{ it.productName }} <UBadge v-if="it.line === 'select'" label="Faisão Select" color="success" variant="subtle" size="sm" class="ml-1 align-middle" />
              </p>
              <p class="text-xs text-muted">
                {{ qty(it.quantity) }} {{ it.unitLabel }}<template v-if="it.quotedPrice">
                  × {{ money(it.quotedPrice) }}
                </template>
              </p>
            </div>
            <span v-if="it.quotedPrice" class="font-medium">{{ money(String(Number(it.quotedPrice) * Number(it.quantity))) }}</span>
            <span v-else class="text-xs italic text-muted">preço a confirmar</span>
          </li>
        </ul>
        <p class="mt-2 text-right text-sm">
          <span class="text-muted">Total estimado:</span>
          <span class="ml-1 font-bold text-highlighted">{{ money(o.estimatedTotal) }}</span>
          <span v-if="o.unpricedCount" class="text-muted"> + itens a confirmar</span>
        </p>
      </UPageCard>

      <div v-if="o.status === 'pending'" class="flex justify-end">
        <UButton label="Cancelar cotação" color="error" variant="ghost" icon="i-lucide-x" data-testid="portal-order-cancel" @click="cancelOpen = true" />
      </div>
      <UModal v-model:open="cancelOpen" title="Cancelar a cotação?" description="O comercial deixa de ver esta cotação.">
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="cancelOpen = false" />
            <UButton label="Cancelar cotação" color="error" :loading="cancelling" data-testid="portal-order-cancel-confirm" @click="cancel" />
          </div>
        </template>
      </UModal>
    </template>
  </div>
</template>
