<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })

type Detail = components['schemas']['PortalPurchaseDetail']

const api = useApi()
const route = useRoute()
const id = Number(route.params.id)
const { data: p, error } = await useAsyncData(`portal-purchase-${id}`, async () => {
  const { data, error } = await api.GET('/portal/purchases/{id}', { params: { path: { id } } })
  if (error) throw createError({ statusCode: 404 })
  return data as Detail
})
useHead({ title: () => p.value ? `Compra nº ${p.value.number} · Área do cliente` : 'Compra' })

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const qty = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const day = (s: string) => formatDate(`${s}T12:00:00`)
const instLabels = { open: 'Em aberto', overdue: 'Vencida', paid: 'Paga', cancelled: 'Cancelada' } as const
const instColors = { open: 'primary', overdue: 'error', paid: 'success', cancelled: 'neutral' } as const
</script>

<template>
  <div class="mx-auto max-w-3xl space-y-5">
    <UButton label="Minhas compras" icon="i-lucide-arrow-left" to="/portal/compras" color="neutral" variant="ghost" size="sm" class="-ml-2" />

    <UAlert v-if="error" color="error" variant="subtle" title="Compra não encontrada" />

    <template v-else-if="p">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-2xl font-bold text-highlighted">
            Compra nº {{ p.number }}
          </h1>
          <p class="text-sm text-muted">
            {{ formatDateTime(p.soldAt) }} · {{ deliveryModeLabels[p.deliveryMode] }}<template v-if="p.deliveryDate">
              em {{ day(p.deliveryDate) }}
            </template><template v-if="p.paymentTerm">
              · {{ p.paymentTerm }}
            </template>
          </p>
        </div>
        <UBadge :label="saleStatusLabels[p.status]" :color="saleStatusColors[p.status]" variant="subtle" size="lg" />
      </div>

      <UPageCard variant="subtle" title="Itens">
        <ul class="divide-y divide-default" data-testid="portal-purchase-items">
          <li v-for="(it, i) in p.items" :key="i" class="flex items-baseline justify-between gap-3 py-2">
            <div class="min-w-0">
              <p class="font-medium text-highlighted">
                {{ it.productName }}
              </p>
              <p class="text-xs text-muted">
                {{ qty(it.quantity) }} {{ it.unitLabel }} × {{ money(it.unitPrice) }}<template v-if="Number(it.discount)">
                  · desconto {{ money(it.discount) }}
                </template>
              </p>
            </div>
            <span class="font-medium text-highlighted">{{ money(it.total) }}</span>
          </li>
        </ul>
        <dl class="mt-3 ml-auto grid max-w-xs grid-cols-2 gap-1 text-sm">
          <template v-if="Number(p.discount)">
            <dt class="text-muted">
              Subtotal
            </dt>
            <dd class="text-right">
              {{ money(p.subtotal) }}
            </dd>
            <dt class="text-muted">
              Desconto
            </dt>
            <dd class="text-right">
              − {{ money(p.discount) }}
            </dd>
          </template>
          <dt class="font-bold text-highlighted">
            Total
          </dt>
          <dd class="text-right font-bold text-highlighted">
            {{ money(p.total) }}
          </dd>
        </dl>
      </UPageCard>

      <UPageCard v-if="p.installments.length" variant="subtle" title="Pagamento">
        <ul class="divide-y divide-default" data-testid="portal-purchase-installments">
          <li v-for="i in p.installments" :key="i.number" class="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
            <div>
              <p class="font-medium text-highlighted">
                {{ p.installments.length > 1 ? `Parcela ${i.number}` : 'Pagamento' }} · vence {{ day(i.dueDate) }}
              </p>
              <p class="text-xs text-muted">
                {{ paymentMethodLabels[i.method as keyof typeof paymentMethodLabels] ?? i.method }}<template v-if="Number(i.paidAmount) && i.state !== 'paid'">
                  · pago {{ money(i.paidAmount) }}, falta {{ money(i.remaining) }}
                </template>
              </p>
            </div>
            <div class="flex items-center gap-3">
              <UBadge :label="instLabels[i.state]" :color="instColors[i.state]" variant="subtle" />
              <span class="w-24 text-right font-medium">{{ money(i.amount) }}</span>
            </div>
          </li>
        </ul>
      </UPageCard>
    </template>
  </div>
</template>
