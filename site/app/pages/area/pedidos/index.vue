<script setup lang="ts">
// Meus pedidos: as compras dos últimos 90 dias (e as que ainda têm o que pagar).
definePageMeta({ layout: 'area', middleware: 'area' })
useHead({ title: 'Meus pedidos · Área do cliente · Irmãos Faisão' })

interface P { id: number, number: number, status: string, deliveryMode: string, deliveryDate: string | null, soldAt: string, total: string, itemCount: number, openAmount: string, nextDue: string | null }
const { data, pending } = await useFetch<{ items: P[], openTotal: string, overdueTotal: string }>('/api/area/purchases', { server: false })
</script>

<template>
  <div class="space-y-4">
    <h1 class="font-display text-3xl font-bold">
      Meus pedidos
    </h1>
    <div class="grid grid-cols-2 gap-3 sm:max-w-md">
      <div class="rounded-2xl border border-black/5 bg-white p-4">
        <p class="text-xs text-site-ink/60">
          Falta pagar
        </p>
        <p class="text-lg font-bold">
          {{ money(data?.openTotal ?? 0) }}
        </p>
      </div>
      <div class="rounded-2xl border border-black/5 bg-white p-4">
        <p class="text-xs text-site-ink/60">
          Vencido
        </p>
        <p class="text-lg font-bold" :class="Number(data?.overdueTotal) ? 'text-site-red' : ''">
          {{ money(data?.overdueTotal ?? 0) }}
        </p>
      </div>
    </div>
    <ul v-if="data?.items.length" class="divide-y divide-black/5 rounded-2xl border border-black/5 bg-white">
      <li v-for="p in data.items" :key="p.id">
        <NuxtLink :to="`/area/pedidos/${p.id}`" class="flex flex-wrap items-center gap-x-4 gap-y-1 p-4 transition hover:bg-site-foot" data-testid="area-purchase">
          <div class="w-32 shrink-0">
            <p class="font-semibold">
              Pedido nº {{ p.number }}
            </p>
            <p class="text-xs text-site-ink/60">
              {{ dateBR(p.soldAt) }}
            </p>
          </div>
          <p class="min-w-0 flex-1 text-sm text-site-ink/70">
            {{ p.itemCount === 1 ? '1 item' : `${p.itemCount} itens` }}<template v-if="Number(p.openAmount)">
              · falta pagar {{ money(p.openAmount) }}<template v-if="p.nextDue">
                (vence {{ dateBR(p.nextDue) }})
              </template>
            </template>
          </p>
          <UBadge :label="purchaseStatus[p.status]?.label ?? p.status" :color="purchaseStatus[p.status]?.color ?? 'neutral'" variant="subtle" />
          <span class="w-28 text-right font-semibold">{{ money(p.total) }}</span>
        </NuxtLink>
      </li>
    </ul>
    <p v-else-if="!pending" class="py-10 text-center text-sm text-site-ink/60">
      Nenhum pedido nos últimos 90 dias.
    </p>
  </div>
</template>
