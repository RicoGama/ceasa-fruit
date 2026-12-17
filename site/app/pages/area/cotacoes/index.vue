<script setup lang="ts">
// Minhas cotações: o que foi enviado e a resposta do comercial.
definePageMeta({ layout: 'area', middleware: 'area' })
useHead({ title: 'Minhas cotações · Área do cliente · Irmãos Faisão' })

interface Summary { id: string, status: string, deliveryMode: string, desiredDate: string, createdAt: string, storeName: string | null, itemCount: number, unpricedCount: number, estimatedTotal: string, saleNumber: number | null, received: boolean }
const { data, pending } = await useFetch<{ items: Summary[] }>('/api/area/quotes', { server: false })
const label = (q: Summary) => q.status === 'accepted' && q.saleNumber ? `Virou o pedido nº ${q.saleNumber}` : quoteStatus[q.status]?.label ?? q.status
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h1 class="font-display text-3xl font-bold">
        Minhas cotações
      </h1>
      <UButton label="Nova cotação" icon="i-lucide-plus" to="/area" class="bg-site-green text-white hover:bg-site-green/90" />
    </div>
    <ul v-if="data?.items.length" class="divide-y divide-black/5 rounded-2xl border border-black/5 bg-white">
      <li v-for="q in data.items" :key="q.id">
        <NuxtLink :to="`/area/cotacoes/${q.id}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 p-4 transition hover:bg-site-foot" data-testid="area-quote">
          <div class="w-32 shrink-0">
            <p class="font-semibold">
              Cotação nº {{ q.id }}
            </p>
            <p class="text-xs text-site-ink/60">
              {{ dateBR(q.createdAt) }}
            </p>
          </div>
          <p class="min-w-0 flex-1 text-sm text-site-ink/70">
            {{ q.itemCount === 1 ? '1 item' : `${q.itemCount} itens` }}<template v-if="q.storeName">
              · Loja {{ q.storeName }}
            </template> · {{ q.deliveryMode === 'delivery' ? 'Entrega' : 'Retirada' }} {{ dateBR(q.desiredDate) }}
          </p>
          <UBadge :label="label(q)" :color="quoteStatus[q.status]?.color ?? 'neutral'" variant="subtle" />
          <span class="w-28 text-right font-semibold">{{ money(q.estimatedTotal) }}<span v-if="q.unpricedCount" class="text-site-ink/50">+</span></span>
        </NuxtLink>
      </li>
    </ul>
    <p v-else-if="!pending" class="py-10 text-center text-sm text-site-ink/60">
      Nenhuma cotação ainda. Monte o seu mix no catálogo.
    </p>
  </div>
</template>
