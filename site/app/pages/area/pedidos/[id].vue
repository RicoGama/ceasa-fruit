<script setup lang="ts">
// Um pedido: itens, parcelas e o que falta pagar.
definePageMeta({ layout: 'area', middleware: 'area' })
const id = String(useRoute().params.id)
interface P {
  number: number, status: string, deliveryMode: string, deliveryDate: string | null, soldAt: string, total: string, subtotal: string, discount: string, paymentTerm: string | null
  openAmount: string, items: { productName: string, unitLabel: string, quantity: string, unitPrice: string, discount: string, total: string }[]
  installments: { number: number, dueDate: string, amount: string, method: string, paidAmount: string, remaining: string, state: string }[]
}
const { data: p, error } = await useFetch<P>(`/api/area/purchases/${id}`, { server: false })
useHead({ title: () => p.value ? `Pedido nº ${p.value.number} · Área do cliente · Irmãos Faisão` : 'Pedido · Área do cliente' })
</script>

<template>
  <div class="mx-auto max-w-3xl space-y-5">
    <UButton label="Meus pedidos" icon="i-lucide-arrow-left" to="/area/pedidos" color="neutral" variant="ghost" size="sm" class="-ml-2" />
    <UAlert v-if="error" color="error" variant="subtle" title="Pedido não encontrado" />
    <template v-if="p">
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h1 class="font-display text-3xl font-bold">
            Pedido nº {{ p.number }}
          </h1>
          <p class="text-sm text-site-ink/60">
            {{ dateTimeBR(p.soldAt) }} · {{ p.deliveryMode === 'delivery' ? 'Entrega' : 'Retirada' }}<template v-if="p.deliveryDate">
              {{ dateBR(p.deliveryDate) }}
            </template><template v-if="p.paymentTerm">
              · {{ p.paymentTerm }}
            </template>
          </p>
        </div>
        <UBadge :label="purchaseStatus[p.status]?.label ?? p.status" :color="purchaseStatus[p.status]?.color ?? 'neutral'" variant="subtle" size="lg" />
      </div>

      <section class="rounded-2xl border border-black/5 bg-white p-5">
        <h2 class="font-semibold">
          Itens
        </h2>
        <ul class="mt-2 divide-y divide-black/5">
          <li v-for="(i, n) in p.items" :key="n" class="flex flex-wrap items-center justify-between gap-2 py-2.5">
            <div>
              <p class="font-medium">
                {{ i.productName }}
              </p>
              <p class="text-xs text-site-ink/60">
                {{ Number(i.quantity).toLocaleString('pt-BR') }} {{ i.unitLabel }} × {{ money(i.unitPrice) }}<template v-if="Number(i.discount)">
                  − {{ money(i.discount) }}
                </template>
              </p>
            </div>
            <span class="text-sm font-medium">{{ money(i.total) }}</span>
          </li>
        </ul>
        <p class="mt-2 text-right text-sm">
          <span class="text-site-ink/60">Total:</span> <span class="font-bold">{{ money(p.total) }}</span>
        </p>
      </section>

      <section v-if="p.installments.length" class="rounded-2xl border border-black/5 bg-white p-5">
        <h2 class="font-semibold">
          Pagamento
        </h2>
        <ul class="mt-2 divide-y divide-black/5 text-sm">
          <li v-for="i in p.installments" :key="i.number" class="flex flex-wrap items-center justify-between gap-2 py-2.5">
            <span>{{ i.number }}ª · vence {{ dateBR(i.dueDate) }} · {{ paymentMethod[i.method] ?? i.method }}</span>
            <span class="flex items-center gap-2">
              <span class="font-medium">{{ money(i.amount) }}</span>
              <UBadge :label="installmentState[i.state] ?? i.state" :color="i.state === 'overdue' ? 'error' : i.state === 'paid' ? 'success' : 'neutral'" variant="subtle" size="sm" />
            </span>
          </li>
        </ul>
        <p v-if="Number(p.openAmount)" class="mt-2 text-right text-sm">
          <span class="text-site-ink/60">Falta pagar:</span> <span class="font-bold">{{ money(p.openAmount) }}</span>
        </p>
      </section>
    </template>
  </div>
</template>
