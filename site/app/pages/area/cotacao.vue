<script setup lang="ts">
// Enviar a cotação: confere os itens, a loja (rede com várias lojas), retirar
// ou receber, a data, e manda ao comercial. O comercial confirma (preço,
// estoque e pagamento) e ela vira pedido, ou responde o motivo.
definePageMeta({ layout: 'area', middleware: 'area' })
useHead({ title: 'Minha cotação · Área do cliente · Irmãos Faisão' })

const area = useArea()
const toast = useToast()
const today = new Intl.DateTimeFormat('sv-SE', { timeZone: 'America/Sao_Paulo' }).format(new Date())
const form = reactive({ deliveryMode: 'pickup' as 'pickup' | 'delivery', desiredDate: today, notes: '' })
const storeModel = computed({ get: () => area.store.value?.id, set: (v: number | undefined) => area.setStore(v ?? null) })
const sending = ref(false)

async function send() {
  if (!area.count.value) return
  if (form.desiredDate < today) return void toast.add({ title: 'A data não pode ser no passado', color: 'error' })
  sending.value = true
  try {
    const q = await $fetch<{ id: string }>('/api/area/quotes', {
      method: 'POST',
      body: {
        deliveryMode: form.deliveryMode, desiredDate: form.desiredDate, notes: form.notes.trim() || undefined, storeId: area.store.value?.id,
        items: area.items.value.map(i => ({ productId: i.productId, line: i.line, unitKind: i.unitKind, packagingId: i.packagingId, quantity: String(i.quantity) })),
      },
    })
    area.clear()
    toast.add({ title: `Cotação nº ${q.id} enviada`, description: 'Você recebe um e-mail quando o comercial responder.', color: 'success' })
    await navigateTo(`/area/cotacoes/${q.id}`)
  }
  catch (e: unknown) {
    toast.add({ title: (e as { data?: { statusMessage?: string } })?.data?.statusMessage || 'Não foi possível enviar. Tente de novo.', color: 'error' })
  }
  sending.value = false
}
</script>

<template>
  <div class="mx-auto max-w-2xl space-y-5">
    <h1 class="font-display text-3xl font-bold">
      Minha cotação
    </h1>

    <div v-if="!area.count.value" class="rounded-2xl border border-dashed border-black/15 p-8 text-center text-site-ink/60">
      <p>Nenhum produto na cotação.</p>
      <UButton label="Ver o catálogo" to="/area" class="mt-3 bg-site-green text-white hover:bg-site-green/90" />
    </div>

    <template v-else>
      <section class="rounded-2xl border border-black/5 bg-white p-5">
        <h2 class="font-semibold">
          Itens
        </h2>
        <ul class="mt-2 divide-y divide-black/5" data-testid="area-cart-items">
          <li v-for="i in area.items.value" :key="`${i.line}/${i.productId}/${i.unitKind}/${i.packagingId}`" class="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
            <div class="min-w-0 basis-full sm:flex-1 sm:basis-auto">
              <p class="font-medium">
                {{ i.productName }} <UBadge v-if="i.line === 'select'" label="Faisão Select" color="success" variant="subtle" size="sm" class="ml-1 align-middle" />
              </p>
              <p class="text-xs text-site-ink/60">
                por {{ unitText(i) }} ·
                <template v-if="i.price">
                  {{ money(i.price) }}
                </template>
                <span v-else class="italic">preço a confirmar</span>
              </p>
            </div>
            <UInputNumber :model-value="i.quantity" :min="0" :step-snapping="false" size="sm" class="w-32" :aria-label="`Quantidade de ${i.productName}`" @update:model-value="(v) => area.set(i, Number(v ?? 0))" />
            <span class="ml-auto w-24 text-right text-sm font-medium">{{ i.price ? money(Number(i.price) * i.quantity) : '—' }}</span>
            <UButton icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" :aria-label="`Tirar ${i.productName}`" @click="area.set(i, 0)" />
          </li>
        </ul>
        <p class="mt-2 text-right text-sm">
          <span class="text-site-ink/60">Total estimado:</span>
          <span class="ml-1 font-bold">{{ money(area.estimated.value) }}</span>
        </p>
        <p v-if="area.unpriced.value" class="text-right text-xs text-site-ink/60">
          + {{ area.unpriced.value === 1 ? '1 item' : `${area.unpriced.value} itens` }} com preço a confirmar
        </p>
      </section>

      <section v-if="area.me.value?.stores.length" class="rounded-2xl border border-black/5 bg-white p-5">
        <h2 class="font-semibold">
          Loja compradora
        </h2>
        <USelect v-model="storeModel" :items="area.me.value.stores.map(s => ({ label: s.name, value: s.id }))" class="mt-2 w-full sm:w-64" />
      </section>

      <section class="rounded-2xl border border-black/5 bg-white p-5">
        <h2 class="font-semibold">
          Entrega
        </h2>
        <div class="mt-3 grid gap-4 sm:grid-cols-2">
          <UFormField label="Como prefere">
            <URadioGroup v-model="form.deliveryMode" :items="[{ value: 'pickup', label: 'Retiro no box' }, { value: 'delivery', label: 'Entregar no meu endereço' }]" />
          </UFormField>
          <UFormField :label="form.deliveryMode === 'delivery' ? 'Quando quer receber' : 'Quando vai retirar'">
            <UInput v-model="form.desiredDate" type="date" :min="today" class="w-full" data-testid="area-date" />
          </UFormField>
          <UFormField label="Observação" class="sm:col-span-2">
            <UTextarea v-model="form.notes" :rows="2" maxlength="500" class="w-full" placeholder="Ex.: tomate mais verde; entregar antes das 7h" />
          </UFormField>
        </div>
      </section>

      <UAlert
        v-if="area.me.value?.cashOnly"
        color="warning"
        variant="subtle"
        icon="i-lucide-wallet"
        title="Há parcelas vencidas na sua conta"
        description="Enquanto houver parcela vencida, esta cotação só pode ser paga à vista (dinheiro, Pix ou cartão na entrega ou na retirada)."
      />
      <UAlert color="info" variant="subtle" icon="i-lucide-info" title="A cotação vai para o comercial" description="Os preços, o estoque e a forma de pagamento são confirmados pelo comercial; confirmada, ela vira pedido. Você recebe um e-mail com a resposta." />
      <div class="flex flex-wrap justify-end gap-2 pb-4">
        <UButton label="Continuar no catálogo" color="neutral" variant="ghost" to="/area" />
        <UButton label="Enviar cotação" icon="i-lucide-send" size="lg" :loading="sending" class="bg-site-red text-white hover:bg-site-red/90" data-testid="area-send" @click="send" />
      </div>
    </template>
  </div>
</template>
