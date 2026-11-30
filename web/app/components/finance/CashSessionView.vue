<script setup lang="ts">
import type { CashSession } from '~/types'

// Resumo de um caixa: o dinheiro da gaveta, o que entrou por forma de
// pagamento, os recebimentos e as sangrias/suprimentos.
defineProps<{ session: CashSession }>()

const money = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const time = (s: string) => new Date(s).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })
const cashIn = (s: CashSession) => s.byMethod.find(m => m.method === 'cash')?.total ?? '0.00'
</script>

<template>
  <div class="space-y-5">
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div class="rounded-xl border border-default bg-default p-3">
        <p class="text-xs text-muted">
          Troco na abertura
        </p>
        <p class="text-lg font-bold text-highlighted">
          {{ money(session.openingAmount) }}
        </p>
      </div>
      <div class="rounded-xl border border-default bg-default p-3">
        <p class="text-xs text-muted">
          Recebido em dinheiro
        </p>
        <p class="text-lg font-bold text-highlighted">
          {{ money(cashIn(session)) }}
        </p>
      </div>
      <div class="rounded-xl border border-default bg-default p-3">
        <p class="text-xs text-muted">
          Sangrias / suprimentos
        </p>
        <p class="text-lg font-bold text-highlighted">
          − {{ money(session.withdrawals) }} / + {{ money(session.supplies) }}
        </p>
      </div>
      <div class="rounded-xl border border-primary bg-accent-soft/40 p-3" data-testid="cash-expected">
        <p class="text-xs text-muted">
          {{ session.closedAt ? 'Devia ter na gaveta' : 'Na gaveta agora' }}
        </p>
        <p class="text-lg font-bold text-highlighted">
          {{ money(session.expectedCash) }}
        </p>
      </div>
    </div>

    <UAlert
      v-if="session.closedAt && session.difference != null"
      :color="Number(session.difference) === 0 ? 'success' : Number(session.difference) < 0 ? 'error' : 'warning'"
      variant="subtle"
      icon="i-lucide-calculator"
      :title="`Contado ${money(session.countedAmount!)} · ${Number(session.difference) === 0 ? 'bateu' : Number(session.difference) < 0 ? `faltou ${money(-Number(session.difference))}` : `sobrou ${money(session.difference)}`}`"
      :description="session.notes ?? undefined"
      data-testid="cash-difference"
    />

    <div>
      <p class="mb-2 text-sm font-medium text-highlighted">
        Recebido no turno · {{ money(session.received) }}
      </p>
      <div class="flex flex-wrap gap-2">
        <UBadge v-for="m in session.byMethod" :key="m.method" :label="`${receiptMethodLabels[m.method]}: ${money(m.total)} (${m.quantity})`" color="neutral" variant="subtle" />
        <span v-if="!session.byMethod.length" class="text-sm text-muted">Nada ainda.</span>
      </div>
    </div>

    <div v-if="session.receipts.length">
      <p class="mb-2 text-sm font-medium text-highlighted">
        Recebimentos
      </p>
      <ul class="divide-y divide-default text-sm">
        <li v-for="r in session.receipts" :key="r.id" class="flex justify-between gap-3 py-1.5" :class="r.reversed ? 'text-muted line-through' : ''">
          <span class="min-w-0 truncate">{{ time(r.createdAt) }} · venda nº {{ r.saleNumber }} · {{ r.customer ?? 'Consumidor' }} · {{ receiptMethodLabels[r.method] }}</span>
          <span class="shrink-0 font-medium">{{ money(r.amount) }}</span>
        </li>
      </ul>
    </div>

    <div v-if="session.movements.length">
      <p class="mb-2 text-sm font-medium text-highlighted">
        Sangrias e suprimentos
      </p>
      <ul class="divide-y divide-default text-sm">
        <li v-for="m in session.movements" :key="m.id" class="flex justify-between gap-3 py-1.5">
          <span class="min-w-0 truncate">{{ time(m.createdAt) }} · {{ cashMovementLabels[m.kind] }} · {{ m.reason }}</span>
          <span class="shrink-0 font-medium" :class="m.kind === 'withdrawal' ? 'text-error' : 'text-success'">{{ m.kind === 'withdrawal' ? '−' : '+' }} {{ money(m.amount) }}</span>
        </li>
      </ul>
    </div>
  </div>
</template>
