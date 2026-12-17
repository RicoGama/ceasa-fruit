<script setup lang="ts">
// Uma cotação: os itens, a situação e a resposta do comercial. Enquanto
// espera, confere de vez em quando se já respondeu.
definePageMeta({ layout: 'area', middleware: 'area' })
const route = useRoute()
const id = String(route.params.id)
useHead({ title: `Cotação nº ${id} · Área do cliente · Irmãos Faisão` })
const toast = useToast()

interface Quote {
  id: string, status: string, deliveryMode: string, desiredDate: string, createdAt: string, storeName: string | null, notes: string | null
  estimatedTotal: string, unpricedCount: number, saleId: number | null, saleNumber: number | null, rejectReason: string | null, received: boolean, cashOnly: boolean
  items: { productName: string, line: string, unitKind: string, unitLabel: string, quantity: string, quotedPrice: string | null }[]
}
const { data: q, refresh, error } = await useFetch<Quote>(`/api/area/quotes/${id}`, { server: false })
let poll: ReturnType<typeof setInterval> | undefined
onMounted(() => { poll = setInterval(() => { if (q.value?.status === 'pending' && document.visibilityState === 'visible') refresh() }, 20_000) })
onBeforeUnmount(() => clearInterval(poll))

const cancelOpen = ref(false)
const cancelling = ref(false)
async function cancel() {
  cancelling.value = true
  try {
    await $fetch(`/api/area/quotes/${id}/cancel`, { method: 'POST' })
    toast.add({ title: 'Cotação cancelada', color: 'success' })
    cancelOpen.value = false
    await refresh()
  }
  catch (e: unknown) {
    toast.add({ title: (e as { data?: { statusMessage?: string } })?.data?.statusMessage || 'Não foi possível cancelar.', color: 'error' })
  }
  cancelling.value = false
}
</script>

<template>
  <div class="mx-auto max-w-3xl space-y-5">
    <UButton label="Minhas cotações" icon="i-lucide-arrow-left" to="/area/cotacoes" color="neutral" variant="ghost" size="sm" class="-ml-2" />
    <UAlert v-if="error" color="error" variant="subtle" title="Cotação não encontrada" />
    <template v-if="q">
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h1 class="font-display text-3xl font-bold">
            Cotação nº {{ q.id }}
          </h1>
          <p class="text-sm text-site-ink/60">
            Enviada {{ dateTimeBR(q.createdAt) }}<template v-if="q.storeName">
              · Loja {{ q.storeName }}
            </template> · {{ q.deliveryMode === 'delivery' ? 'Entrega' : 'Retirada' }} {{ dateBR(q.desiredDate) }}
          </p>
        </div>
        <UBadge :label="quoteStatus[q.status]?.label ?? q.status" :color="quoteStatus[q.status]?.color ?? 'neutral'" variant="subtle" size="lg" data-testid="area-quote-status" />
      </div>

      <UAlert v-if="q.status === 'pending' && !q.received" color="neutral" variant="subtle" icon="i-lucide-cloud-upload" title="Enviada, entrando no sistema" description="Ela chega ao comercial em instantes." />
      <UAlert v-else-if="q.status === 'pending'" color="warning" variant="subtle" icon="i-lucide-clock" title="Aguardando o comercial" description="Os preços, o estoque e o pagamento são confirmados pelo comercial; confirmada, a cotação vira pedido. Você recebe um e-mail com a resposta." />
      <UAlert v-if="q.status === 'accepted'" color="success" variant="subtle" icon="i-lucide-check-circle" :title="`Confirmada: virou o pedido nº ${q.saleNumber}`" :actions="q.saleId ? [{ label: 'Ver o pedido', to: `/area/pedidos/${q.saleId}`, color: 'success', variant: 'outline' }] : []" />
      <UAlert v-if="q.status === 'rejected'" color="error" variant="subtle" icon="i-lucide-x-circle" title="Não confirmada" :description="q.rejectReason ?? undefined" />
      <UAlert v-if="q.cashOnly" color="warning" variant="subtle" icon="i-lucide-wallet" title="Pagamento à vista" description="Há parcelas vencidas na sua conta: esta cotação só pode ser paga à vista." />

      <section class="rounded-2xl border border-black/5 bg-white p-5">
        <h2 class="font-semibold">
          Itens
        </h2>
        <ul class="mt-2 divide-y divide-black/5">
          <li v-for="(i, n) in q.items" :key="n" class="flex flex-wrap items-center justify-between gap-2 py-2.5">
            <div>
              <p class="font-medium">
                {{ i.productName }} <UBadge v-if="i.line === 'select'" label="Faisão Select" color="success" variant="subtle" size="sm" />
              </p>
              <p class="text-xs text-site-ink/60">
                {{ Number(i.quantity).toLocaleString('pt-BR') }} {{ unitText(i) }}
              </p>
            </div>
            <span v-if="i.quotedPrice" class="text-sm font-medium">{{ money(Number(i.quotedPrice) * Number(i.quantity)) }}</span>
            <span v-else class="text-sm italic text-site-ink/60">preço a confirmar</span>
          </li>
        </ul>
        <p class="mt-2 text-right text-sm">
          <span class="text-site-ink/60">Total estimado:</span>
          <span class="ml-1 font-bold">{{ money(q.estimatedTotal) }}</span><span v-if="q.unpricedCount" class="text-site-ink/60"> + itens a confirmar</span>
        </p>
        <p v-if="q.notes" class="mt-3 text-sm text-site-ink/70">
          Observação: {{ q.notes }}
        </p>
      </section>

      <div v-if="q.status === 'pending'" class="flex justify-end">
        <UButton label="Cancelar cotação" color="error" variant="ghost" icon="i-lucide-x" @click="cancelOpen = true" />
      </div>
      <UModal v-model:open="cancelOpen" title="Cancelar a cotação?" description="O comercial deixa de ver esta cotação.">
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="cancelOpen = false" />
            <UButton label="Cancelar cotação" color="error" :loading="cancelling" @click="cancel" />
          </div>
        </template>
      </UModal>
    </template>
  </div>
</template>
