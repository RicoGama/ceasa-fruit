<script setup lang="ts">
definePageMeta({ layout: 'portal' })
useHead({ title: 'Minha cotação · Área do cliente' })

// Enviar a cotação: confere os itens, a loja (rede com várias lojas),
// retirar ou receber, a data, e manda ao comercial. O box confirma (com os
// preços e o pagamento) e ela vira pedido, ou responde o motivo.
const api = useApi()
const toast = useToast()
const cart = usePortalCartStore()
const portal = usePortalStore()
const storeModel = computed({
  get: () => cart.store?.id,
  set: (v: number | undefined) => { cart.storeId = v ?? null },
})
const today = new Date().toLocaleDateString('sv-SE')
const form = reactive({ deliveryMode: 'pickup' as 'pickup' | 'delivery', desiredDate: today, notes: '' })
const sending = ref(false)
const money = (v: number | string) => Number(v).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

// Cliente com parcela vencida: o pedido é pago à vista (o box confirma).
const { data: purchases } = useLazyAsyncData('portal-order-overdue', async () => {
  const { data } = await api.GET('/portal/purchases', { params: { query: { page: 1, pageSize: 1 } } })
  return data ?? null
}, { server: false })
const overdue = computed(() => Number(purchases.value?.overdueTotal ?? 0))

async function send() {
  if (!cart.count) return
  if (form.desiredDate < today) return void toast.add({ title: 'A data não pode ser no passado', color: 'error' })
  sending.value = true
  const { data, error } = await api.POST('/portal/orders', {
    body: {
      deliveryMode: form.deliveryMode, desiredDate: form.desiredDate, notes: form.notes.trim() || undefined,
      storeId: cart.store?.id ?? undefined,
      items: cart.items.map(i => ({ productId: i.productId, line: i.line ?? 'conventional', unitKind: i.unitKind, packagingId: i.packagingId ?? undefined, quantity: String(i.quantity) })),
    },
  })
  sending.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  cart.clear()
  toast.add({ title: `Cotação nº ${data!.id} enviada`, description: 'Você recebe um e-mail quando o comercial responder.', color: 'success' })
  await navigateTo(`/portal/pedidos/${data!.id}`)
}
</script>

<template>
  <div class="mx-auto max-w-2xl space-y-5">
    <h1 class="text-2xl font-bold text-highlighted">
      Minha cotação
    </h1>

    <div v-if="!cart.count" class="rounded-xl border border-dashed border-default p-8 text-center text-muted">
      <p>Nenhum produto na cotação.</p>
      <UButton label="Ver o catálogo" to="/portal/produtos" class="mt-3" />
    </div>

    <template v-else>
      <UPageCard variant="subtle" title="Itens">
        <ul class="divide-y divide-default" data-testid="portal-cart-items">
          <li v-for="i in cart.items" :key="`${i.line ?? 'conventional'}/${i.productId}/${i.unitKind}/${i.packagingId}`" class="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
            <div class="min-w-0 basis-full sm:flex-1 sm:basis-auto">
              <p class="font-medium text-highlighted">
                {{ i.productName }} <UBadge v-if="i.line === 'select'" label="Faisão Select" color="success" variant="subtle" size="sm" class="ml-1 align-middle" />
              </p>
              <p class="text-xs text-muted">
                {{ i.unitKind === 'kg' ? 'por kg' : `por ${i.unitLabel}` }} ·
                <template v-if="i.price">
                  {{ money(i.price) }}
                </template>
                <span v-else class="italic">preço a confirmar</span>
              </p>
            </div>
            <UInputNumber
              :model-value="i.quantity"
              :min="0"
              :step-snapping="false"
              size="sm"
              class="w-32"
              :aria-label="`Quantidade de ${i.productName}`"
              @update:model-value="(v) => cart.set(i, Number(v ?? 0))"
            />
            <span class="ml-auto w-24 text-right text-sm font-medium">{{ i.price ? money(Number(i.price) * i.quantity) : '—' }}</span>
            <UButton icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" :aria-label="`Tirar ${i.productName}`" @click="cart.set(i, 0)" />
          </li>
        </ul>
        <p class="mt-2 text-right text-sm">
          <span class="text-muted">Total estimado:</span>
          <span class="ml-1 font-bold text-highlighted">{{ money(cart.estimated) }}</span>
        </p>
        <p v-if="cart.unpriced" class="text-right text-xs text-muted">
          + {{ cart.unpriced === 1 ? '1 item' : `${cart.unpriced} itens` }} com preço a confirmar
        </p>
      </UPageCard>

      <UPageCard v-if="portal.me?.stores.length" variant="subtle" title="Loja compradora">
        <USelect v-model="storeModel" :items="portal.me.stores.map(s => ({ label: s.name, value: s.id }))" class="w-full sm:w-64" data-testid="portal-order-store" />
      </UPageCard>

      <UPageCard variant="subtle" title="Entrega">
        <div class="grid gap-4 sm:grid-cols-2">
          <UFormField label="Como prefere">
            <URadioGroup v-model="form.deliveryMode" :items="[{ value: 'pickup', label: 'Retiro no box' }, { value: 'delivery', label: 'Entregar no meu endereço' }]" data-testid="portal-order-delivery" />
          </UFormField>
          <UFormField :label="form.deliveryMode === 'delivery' ? 'Quando quer receber' : 'Quando vai retirar'">
            <UInput v-model="form.desiredDate" type="date" :min="today" class="w-full" data-testid="portal-order-date" />
          </UFormField>
          <UFormField label="Observação" class="sm:col-span-2">
            <UTextarea v-model="form.notes" :rows="2" maxlength="500" class="w-full" placeholder="Ex.: tomate mais verde; entregar antes das 7h" data-testid="portal-order-notes" />
          </UFormField>
        </div>
      </UPageCard>

      <UAlert
        v-if="overdue"
        color="warning"
        variant="subtle"
        icon="i-lucide-wallet"
        :title="`Você tem ${money(overdue)} em parcelas vencidas`"
        description="Enquanto houver parcela vencida, este pedido só pode ser pago à vista (dinheiro, PIX ou cartão na entrega ou na retirada)."
        data-testid="portal-order-cash-only"
      />
      <UAlert
        color="info"
        variant="subtle"
        icon="i-lucide-info"
        title="A cotação vai para o comercial"
        description="Os preços, o estoque e a forma de pagamento são confirmados pelo comercial; confirmada, ela vira pedido. Você recebe um e-mail com a resposta."
      />
      <div class="flex flex-wrap justify-end gap-2 pb-4">
        <UButton label="Continuar no catálogo" color="neutral" variant="ghost" to="/portal/produtos" />
        <UButton label="Enviar cotação" icon="i-lucide-send" size="lg" :loading="sending" data-testid="portal-order-send" @click="send" />
      </div>
    </template>
  </div>
</template>
