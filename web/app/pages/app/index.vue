<script setup lang="ts">
import type { components } from '~/types/api'

// Visão geral (painel do gestor): cotações, vendas, compras, perdas e estoque
// por lote de verdade, no mês escolhido e no box escolhido (ou em todos).
// Mês corrente: até hoje, comparado com os mesmos dias do mês anterior.
definePageMeta({ layout: 'dashboard' })
useHead({ title: 'Visão geral · CEASA Fruit' })

type Dashboard = components['schemas']['Dashboard']
type DashProduct = components['schemas']['DashProduct']

const auth = useAuthStore()
const api = useApi()
const unitsState = useUnits()
const canSee = computed(() => auth.can('dashboard.view'))

// Período: os últimos 12 meses.
const monthFormatter = new Intl.DateTimeFormat('pt-BR', { month: 'long', year: 'numeric', timeZone: 'UTC' })
const periods = Array.from({ length: 12 }, (_, i) => {
  const d = new Date()
  d.setUTCDate(1)
  d.setUTCMonth(d.getUTCMonth() - i)
  const label = monthFormatter.format(d)
  const value = `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`
  return { label: label.charAt(0).toUpperCase() + label.slice(1), value }
})
const month = ref(periods[0]!.value)

// Box: todos (padrão do gestor) ou um.
const unit = ref<number>(0)
const unitItems = computed(() => [
  { label: 'Todos os boxes', value: 0 },
  ...unitsState.units.value.map(u => ({ label: u.name, value: u.id })),
])

const data = ref<Dashboard | null>(null)
const loading = ref(false)
const error = ref('')
async function load() {
  if (!canSee.value) return
  loading.value = true
  const { data: d, error: e } = await api.GET('/dashboard', { params: { query: { month: month.value, unitId: unit.value || undefined } } })
  loading.value = false
  if (e) {
    error.value = 'Não foi possível carregar o painel.'
    return
  }
  error.value = ''
  data.value = d as Dashboard
}
watch([month, unit], load)
onMounted(() => {
  void unitsState.load()
  void load()
})
useLiveRefresh(['sales', 'stock', 'inbox', 'purchases'], load)

// --- Números -------------------------------------------------------------------------------
const num = (s?: string | null) => Number(s ?? 0)
const kg = (s?: string | null) => `${Math.round(num(s)).toLocaleString('pt-BR')} kg`
const int = (n?: number) => (n ?? 0).toLocaleString('pt-BR')
// Variação contra o período anterior (null = não dá para comparar).
function delta(cur?: string | number, prev?: string | number) {
  const c = Number(cur ?? 0)
  const p = Number(prev ?? 0)
  if (!p) return null
  return Math.round(((c - p) / p) * 100)
}
const deltaText = (d: number | null) => d === null ? '' : d > 999 ? '+999%' : `${d > 0 ? '+' : ''}${d}%`

const prevLabel = computed(() => {
  const p = data.value?.period
  if (!p) return ''
  const f = (s: string) => s.slice(0, 10).split('-').reverse().slice(0, 2).join('/')
  return `${f(p.prevFrom)} a ${f(p.prevTo)}`
})
const isCurrentMonth = computed(() => month.value === periods[0]!.value)

const lossRate = computed(() => {
  const d = data.value
  if (!d || !num(d.purchases.kg)) return null
  return Math.round((num(d.losses.kg) / num(d.purchases.kg)) * 1000) / 10
})

const kpis = computed(() => {
  const d = data.value
  if (!d) return []
  const sales = delta(d.sales.total.value, d.sales.total.previous)
  const purchases = delta(d.purchases.total.value, d.purchases.total.previous)
  const losses = delta(d.losses.total.value, d.losses.total.previous)
  return [
    {
      label: 'Pedidos em aberto', value: int(d.quotes.open), icon: 'i-lucide-inbox', tone: 'brand' as const, to: '/app/sales/inbox',
      caption: `${int(d.quotes.waiting)} sem ninguém atendendo · ${int(d.quotes.received)} chegaram no mês`,
      delta: null, good: true,
    },
    {
      label: 'Vendas', value: formatMoney(d.sales.total.value), icon: 'i-lucide-shopping-cart', tone: 'brand' as const, to: '/app/sales',
      caption: `${int(d.sales.count)} vendas · ticket médio ${formatMoney(d.sales.averageTicket)}`,
      delta: sales, good: (sales ?? 0) >= 0,
    },
    {
      label: 'Compras', value: formatMoney(d.purchases.total.value), icon: 'i-lucide-package-plus', tone: 'brand' as const, to: '/app/purchases',
      caption: `${int(d.purchases.entries)} entradas · ${kg(d.purchases.kg)}`,
      delta: purchases, good: true,
    },
    {
      label: 'Perdas', value: formatMoney(d.losses.total.value), icon: 'i-lucide-trending-down', tone: 'warning' as const, to: '/app/stock',
      caption: `${kg(d.losses.kg)}${lossRate.value !== null ? ` · ${lossRate.value.toLocaleString('pt-BR')}% do que entrou` : ''}`,
      delta: losses, good: (losses ?? 0) <= 0,
    },
  ]
})

// --- Gráfico por fruta (kg): mês × mês anterior -------------------------------------------
const chartMode = ref<'sales' | 'purchases' | 'losses'>('sales')
const chartModes = [
  { v: 'sales', l: 'Vendas' },
  { v: 'purchases', l: 'Compras' },
  { v: 'losses', l: 'Perdas' },
] as const
const short = (p: DashProduct) => p.name.length > 12 ? `${p.name.slice(0, 11)}…` : p.name
const series = computed(() => {
  const list = (data.value?.products ?? []).map((p) => {
    const [cur, prev] = chartMode.value === 'sales'
      ? [num(p.salesKg), num(p.salesKgPrev)]
      : chartMode.value === 'purchases'
        ? [num(p.purchasesKg), num(p.purchasesKgPrev)]
        : [num(p.lossesKg), 0]
    return { id: p.id, label: short(p), name: p.name, cur, prev }
  })
  return list.filter(x => x.cur || x.prev).sort((a, b) => b.cur - a.cur || b.prev - a.prev).slice(0, 6)
})
const chartMax = computed(() => {
  const m = Math.max(1, ...series.value.flatMap(s => [s.cur, s.prev]))
  const pow = 10 ** Math.floor(Math.log10(m))
  return Math.ceil(m / pow) * pow
})
const ticks = computed(() => [1, 0.75, 0.5, 0.25, 0].map(f => chartMax.value * f))
const tickText = (n: number) => n >= 1000 ? `${(n / 1000).toLocaleString('pt-BR', { maximumFractionDigits: 1 })} mil` : Math.round(n).toLocaleString('pt-BR')
const monthShort = (iso?: string) => {
  if (!iso) return ''
  const s = new Intl.DateTimeFormat('pt-BR', { month: 'short', timeZone: 'UTC' }).format(new Date(`${iso.slice(0, 10)}T12:00:00Z`)).replace('.', '')
  return s.charAt(0).toUpperCase() + s.slice(1)
}

// --- O que pede ação ---------------------------------------------------------------------
const attention = computed(() => {
  const a = data.value?.attention
  if (!a) return []
  return [
    { n: a.inboxNew, label: ['pedido na caixa sem ninguém atendendo', 'pedidos na caixa sem ninguém atendendo'], to: '/app/sales/inbox', icon: 'i-lucide-inbox', tone: 'warning' },
    { n: a.webPending, label: ['pedido da área do cliente para confirmar', 'pedidos da área do cliente para confirmar'], to: '/app/sales/web-orders', icon: 'i-lucide-globe', tone: 'warning' },
    { n: a.shortages, label: ['pedido com falta de estoque', 'pedidos com falta de estoque'], to: '/app/sales/shortages', icon: 'i-lucide-package-x', tone: 'error' },
    { n: a.lotsHeld, label: ['lote em avaliação', 'lotes em avaliação'], to: '/app/stock?aba=avaliacao', icon: 'i-lucide-shield-alert', tone: 'warning' },
    { n: a.lotsExpiring, label: ['lote vencendo em até 2 dias', 'lotes vencendo em até 2 dias'], to: '/app/stock', icon: 'i-lucide-calendar-clock', tone: 'error' },
    { n: data.value?.proposals.expired ?? 0, label: ['proposta de preço vencida sem resposta', 'propostas de preço vencidas sem resposta'], to: '/app/sales/inbox', icon: 'i-lucide-receipt-text', tone: 'warning' },
    { n: a.purchasesLate, label: ['pedido de compra atrasado', 'pedidos de compra atrasados'], to: '/app/purchases', icon: 'i-lucide-truck', tone: 'warning' },
    { n: a.transfersArriving, label: ['transferência chegando', 'transferências chegando'], to: '/app/stock/transfers', icon: 'i-lucide-arrow-right-left', tone: 'info' },
  ].filter(x => x.n > 0).map(x => ({ ...x, text: x.label[x.n === 1 ? 0 : 1]! }))
})
const toneClass = {
  warning: 'bg-warning/12 text-warning',
  error: 'bg-error/12 text-error',
  info: 'bg-info/12 text-info',
  brand: 'bg-accent-soft text-brand-800 dark:text-brand-200',
} as Record<string, string>

const ageBars = computed(() => {
  const s = data.value?.stock
  if (!s || !s.lots) return []
  return [
    { label: 'Até 2 dias', n: s.fresh, cls: 'bg-success' },
    { label: '3 a 5 dias', n: s.middle, cls: 'bg-warning' },
    { label: 'Mais de 5 dias', n: s.old, cls: 'bg-error' },
  ].map(b => ({ ...b, pct: (b.n / s.lots) * 100 }))
})

const sinceText = (iso: string) => {
  const mins = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 60000))
  if (mins < 60) return `há ${mins} min`
  const h = Math.round(mins / 60)
  if (h < 48) return `há ${h} h`
  return `há ${Math.round(h / 24)} dias`
}

const tableRows = computed(() => (data.value?.products ?? []).slice(0, 30))
</script>

<template>
  <UDashboardPanel id="home" :ui="{ body: 'bg-canvas gap-6 lg:p-8' }">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <!-- Cabeçalho da página -->
      <div class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p class="text-xs font-bold uppercase tracking-[0.14em] text-muted">
            Gestão comercial
          </p>
          <h1 class="mt-1 text-4xl font-extrabold tracking-tight text-highlighted">
            Visão geral
          </h1>
          <p class="mt-1 text-muted">
            Cotações, vendas, compras, perdas e estoque por lote{{ isCurrentMonth ? ', do mês até hoje' : '' }}.
          </p>
        </div>
        <div v-if="canSee" class="flex flex-wrap gap-3">
          <div v-if="unitsState.multi.value" class="flex flex-col gap-1">
            <span class="text-xs font-semibold text-muted">Box</span>
            <USelect v-model="unit" :items="unitItems" class="w-52" :ui="{ base: 'rounded-xl bg-default' }" data-testid="dash-unit" />
          </div>
          <div class="flex flex-col gap-1">
            <span class="text-xs font-semibold text-muted">Período</span>
            <USelect v-model="month" :items="periods" class="w-52" :ui="{ base: 'rounded-xl bg-default' }" data-testid="dash-month" />
          </div>
        </div>
      </div>

      <!-- Sem acesso ao painel: só a abertura -->
      <section v-if="!canSee" class="relative shrink-0 overflow-hidden rounded-3xl bg-brand-900 text-white shadow-sm dark:bg-brand-950">
        <div class="grid lg:grid-cols-[1.1fr_1fr]">
          <div class="relative z-10 p-8 lg:p-10">
            <p class="flex items-center gap-2 text-xs font-bold uppercase tracking-[0.16em] text-white/80">
              <UIcon name="i-lucide-leaf" class="size-4" />
              {{ auth.company?.tradeName || auth.company?.name }}
            </p>
            <h2 class="mt-3 text-4xl font-extrabold tracking-tight lg:text-5xl">
              Bom trabalho, {{ auth.user?.name?.split(' ')[0] }}
            </h2>
            <p class="mt-3 max-w-md text-white/80">
              Use o menu ao lado para chegar às suas telas. Os números da empresa ficam com quem tem acesso ao painel do gestor.
            </p>
          </div>
          <div class="h-48 lg:h-auto lg:min-h-64">
            <HeroIllustration />
          </div>
        </div>
      </section>

      <template v-else>
        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />

        <!-- Indicadores -->
        <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-4" data-testid="dash-kpis">
          <template v-if="data">
            <NuxtLink v-for="k in kpis" :key="k.label" :to="k.to" class="group rounded-2xl bg-default p-5 ring ring-default transition hover:ring-accented">
              <div class="flex items-start justify-between">
                <span class="flex size-10 items-center justify-center rounded-xl" :class="toneClass[k.tone]">
                  <UIcon :name="k.icon" class="size-5" />
                </span>
                <UTooltip v-if="k.delta !== null" :text="`Comparado com ${prevLabel}`">
                  <span class="rounded-lg px-2 py-0.5 text-xs font-bold" :class="k.good ? 'bg-success/12 text-success' : 'bg-error/12 text-error'">
                    {{ deltaText(k.delta) }}
                  </span>
                </UTooltip>
                <UIcon v-else name="i-lucide-arrow-up-right" class="size-4 text-dimmed group-hover:text-highlighted" />
              </div>
              <p class="mt-5 text-sm font-semibold text-muted">
                {{ k.label }}
              </p>
              <p class="mt-1 text-3xl font-extrabold tracking-tight text-highlighted tabular-nums">
                {{ k.value }}
              </p>
              <p class="mt-1 text-xs text-muted">
                {{ k.caption }}
              </p>
            </NuxtLink>
          </template>
          <template v-else>
            <USkeleton v-for="i in 4" :key="i" class="h-40 rounded-2xl" />
          </template>
        </div>

        <div class="grid gap-4 xl:grid-cols-[1.8fr_1fr]">
          <!-- Gráfico por fruta -->
          <section class="min-w-0 rounded-2xl bg-default p-6 ring ring-default" data-testid="dash-chart">
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h3 class="text-lg font-bold text-highlighted">
                  {{ chartModes.find(m => m.v === chartMode)!.l }} por fruta
                </h3>
                <p class="text-sm text-muted">
                  Volume em kg, pelo peso médio de cada produto
                </p>
              </div>
              <div class="flex flex-wrap items-center gap-4">
                <div class="flex rounded-xl bg-elevated p-1 text-sm font-semibold">
                  <button
                    v-for="opt in chartModes"
                    :key="opt.v"
                    type="button"
                    class="rounded-lg px-3 py-1.5 transition-colors"
                    :class="chartMode === opt.v ? 'bg-default text-highlighted shadow-sm' : 'text-muted hover:text-highlighted'"
                    @click="chartMode = opt.v"
                  >
                    {{ opt.l }}
                  </button>
                </div>
                <div v-if="data" class="hidden items-center gap-3 text-xs text-muted sm:flex">
                  <span class="flex items-center gap-1.5"><span class="size-2.5 rounded-sm bg-brand-700 dark:bg-brand-400" />{{ monthShort(data.period.from) }}</span>
                  <span v-if="chartMode !== 'losses'" class="flex items-center gap-1.5"><span class="size-2.5 rounded-sm bg-accent-strong" />{{ monthShort(data.period.prevFrom) }}</span>
                </div>
              </div>
            </div>

            <p v-if="data && !series.length" class="mt-10 mb-6 text-center text-sm text-muted">
              Nenhum movimento em kg neste período.
            </p>
            <div v-else class="mt-6 grid grid-cols-[3rem_1fr] gap-2">
              <div class="flex h-64 flex-col justify-between text-right text-[11px] text-dimmed">
                <span v-for="t in ticks" :key="t">{{ tickText(t) }}</span>
              </div>
              <div class="relative h-64">
                <div class="absolute inset-0 flex flex-col justify-between">
                  <div v-for="t in ticks" :key="t" class="border-t border-dashed border-default" />
                </div>
                <div class="relative flex h-full items-end justify-around">
                  <div v-for="item in series" :key="item.id" class="flex h-full items-end gap-1">
                    <UTooltip :text="`${item.name} · ${monthShort(data?.period.from)}: ${Math.round(item.cur).toLocaleString('pt-BR')} kg`">
                      <div class="w-5 rounded-t-md bg-brand-700 sm:w-8 dark:bg-brand-400" :style="{ height: `${(item.cur / chartMax) * 100}%` }" />
                    </UTooltip>
                    <UTooltip v-if="chartMode !== 'losses'" :text="`${item.name} · ${monthShort(data?.period.prevFrom)}: ${Math.round(item.prev).toLocaleString('pt-BR')} kg`">
                      <div class="w-5 rounded-t-md bg-accent-strong sm:w-8" :style="{ height: `${(item.prev / chartMax) * 100}%` }" />
                    </UTooltip>
                  </div>
                </div>
              </div>
              <div />
              <div class="flex justify-around gap-1 text-center text-xs font-semibold text-highlighted">
                <span v-for="item in series" :key="item.id" class="min-w-0 truncate">{{ item.label }}</span>
              </div>
            </div>
            <p v-if="data?.productsWithoutWeight" class="mt-4 text-xs text-muted">
              {{ data.productsWithoutWeight }} produto(s) sem peso médio no cadastro contam 0 kg. Os valores em R$ contam todos.
            </p>
          </section>

          <!-- O que pede ação -->
          <section class="rounded-2xl bg-default p-6 ring ring-default" data-testid="dash-attention">
            <div class="flex items-start justify-between">
              <div>
                <h3 class="text-lg font-bold text-highlighted">
                  Pede ação agora
                </h3>
                <p class="text-sm text-muted">
                  O que está parado esperando alguém.
                </p>
              </div>
              <span class="flex size-10 items-center justify-center rounded-xl bg-accent-soft text-brand-800 dark:text-brand-200">
                <UIcon name="i-lucide-bell" class="size-5" />
              </span>
            </div>
            <ul v-if="attention.length" class="mt-4 divide-y divide-default">
              <li v-for="a in attention" :key="a.to + a.icon">
                <NuxtLink :to="a.to" class="-mx-1 flex items-center gap-3 rounded-lg px-1 py-3 transition-colors hover:bg-elevated/50">
                  <span class="flex size-10 shrink-0 items-center justify-center rounded-xl" :class="toneClass[a.tone]">
                    <UIcon :name="a.icon" class="size-5" />
                  </span>
                  <span class="min-w-0 flex-1 text-sm text-highlighted">
                    <strong class="text-base">{{ a.n }}</strong> {{ a.text }}
                  </span>
                  <UIcon name="i-lucide-chevron-right" class="size-4 text-dimmed" />
                </NuxtLink>
              </li>
            </ul>
            <p v-else-if="data" class="mt-6 flex items-center gap-2 text-sm text-muted">
              <UIcon name="i-lucide-circle-check" class="size-5 text-success" /> Nada parado agora.
            </p>

            <template v-if="data?.openOrders.length">
              <p class="mt-5 text-xs font-bold uppercase tracking-wider text-muted">
                Pedidos esperando há mais tempo
              </p>
              <ul class="mt-2 space-y-1">
                <li v-for="o in data.openOrders" :key="o.id">
                  <NuxtLink :to="`/app/sales/inbox?pedido=${o.id}`" class="-mx-1 flex items-center gap-2 rounded-lg px-1 py-1.5 text-sm hover:bg-elevated/50">
                    <UIcon :name="inboxSourceIcons[o.source as keyof typeof inboxSourceIcons]" class="size-4 shrink-0 text-muted" />
                    <span class="min-w-0 flex-1 truncate text-highlighted">{{ o.who }}</span>
                    <span class="shrink-0 text-xs" :class="o.status === 'new' ? 'text-warning' : 'text-muted'">
                      {{ o.status === 'new' ? sinceText(o.receivedAt) : (o.assignedName ?? 'em atendimento') }}
                    </span>
                  </NuxtLink>
                </li>
              </ul>
            </template>
          </section>
        </div>

        <div v-if="data" class="grid gap-4 lg:grid-cols-2 2xl:grid-cols-4">
          <!-- Estoque por lote -->
          <section class="rounded-2xl bg-default p-6 ring ring-default" data-testid="dash-stock">
            <NuxtLink to="/app/stock" class="flex items-start justify-between">
              <div>
                <h3 class="text-lg font-bold text-highlighted">
                  Estoque por lote
                </h3>
                <p class="text-sm text-muted">
                  Agora, pela idade do lote
                </p>
              </div>
              <UIcon name="i-lucide-arrow-up-right" class="size-4 text-dimmed" />
            </NuxtLink>
            <div class="mt-4 flex items-baseline gap-3">
              <p class="text-3xl font-extrabold tabular-nums text-highlighted">
                {{ int(data.stock.lots) }}
              </p>
              <p class="text-sm text-muted">
                lotes · {{ kg(data.stock.kg) }} · {{ formatMoney(data.stock.value) }} ao custo
              </p>
            </div>
            <div v-if="ageBars.length" class="mt-4 flex h-3 overflow-hidden rounded-full bg-elevated">
              <div v-for="b in ageBars" :key="b.label" :class="b.cls" :style="{ width: `${b.pct}%` }" />
            </div>
            <ul class="mt-3 space-y-1.5 text-sm">
              <li v-for="b in ageBars" :key="b.label" class="flex items-center gap-2">
                <span class="size-2.5 rounded-sm" :class="b.cls" />
                <span class="flex-1 text-muted">{{ b.label }}</span>
                <span class="font-semibold tabular-nums text-highlighted">{{ b.n }}</span>
              </li>
            </ul>
            <div class="mt-4 flex flex-wrap gap-2">
              <UBadge v-if="data.stock.old" :label="`${data.stock.old} para sair primeiro`" color="error" variant="subtle" />
              <UBadge v-if="data.stock.priority" :label="`${data.stock.priority} marcados “sai antes”`" color="warning" variant="subtle" />
              <UBadge v-if="data.stock.held" :label="`${data.stock.held} em avaliação`" color="warning" variant="subtle" />
              <UBadge v-if="data.stock.expiring" :label="`${data.stock.expiring} vencendo`" color="error" variant="subtle" />
            </div>
          </section>

          <!-- Perdas por motivo -->
          <section class="rounded-2xl bg-default p-6 ring ring-default" data-testid="dash-losses">
            <h3 class="text-lg font-bold text-highlighted">
              Perdas por motivo
            </h3>
            <p class="text-sm text-muted">
              No período, ao custo de compra
            </p>
            <p v-if="!data.losses.reasons.length" class="mt-6 flex items-center gap-2 text-sm text-muted">
              <UIcon name="i-lucide-circle-check" class="size-5 text-success" /> Nenhuma perda registrada.
            </p>
            <ul v-else class="mt-4 space-y-3">
              <li v-for="r in data.losses.reasons" :key="r.reason">
                <div class="flex items-center justify-between text-sm">
                  <span class="text-highlighted">{{ lossReasonLabels[r.reason] }}</span>
                  <span class="font-semibold tabular-nums text-highlighted">{{ formatMoney(r.total) }}</span>
                </div>
                <div class="mt-1 h-2 overflow-hidden rounded-full bg-elevated">
                  <div class="h-full rounded-full bg-error/70" :style="{ width: `${num(data.losses.total.value) ? (num(r.total) / num(data.losses.total.value)) * 100 : 0}%` }" />
                </div>
              </li>
            </ul>
          </section>

          <!-- Propostas de preço -->
          <section class="rounded-2xl bg-default p-6 ring ring-default" data-testid="dash-proposals">
            <NuxtLink to="/app/sales/inbox" class="flex items-start justify-between">
              <div>
                <h3 class="text-lg font-bold text-highlighted">
                  Propostas de preço
                </h3>
                <p class="text-sm text-muted">
                  Respondidas no período
                </p>
              </div>
              <UIcon name="i-lucide-arrow-up-right" class="size-4 text-dimmed" />
            </NuxtLink>
            <p v-if="!data.proposals.sent" class="mt-6 text-sm text-muted">
              Nenhuma proposta no período.
            </p>
            <template v-else>
              <div class="mt-4 flex items-baseline gap-3">
                <p class="text-3xl font-extrabold tabular-nums text-highlighted">
                  {{ Math.round((data.proposals.accepted / data.proposals.sent) * 100) }}%
                </p>
                <p class="text-sm text-muted">
                  fecharam · {{ formatMoney(data.proposals.acceptedValue) }}
                </p>
              </div>
              <ul class="mt-3 space-y-1.5 text-sm">
                <li class="flex justify-between">
                  <span class="text-muted">Enviadas</span><span class="font-semibold tabular-nums text-highlighted">{{ data.proposals.sent }}</span>
                </li>
                <li class="flex justify-between">
                  <span class="text-muted">Aceitas</span><span class="font-semibold tabular-nums text-success">{{ data.proposals.accepted }}</span>
                </li>
                <li class="flex justify-between">
                  <span class="text-muted">Esperando resposta</span><span class="font-semibold tabular-nums text-highlighted">{{ data.proposals.waiting }}</span>
                </li>
                <li class="flex justify-between">
                  <span class="text-muted">Perdidas</span><span class="font-semibold tabular-nums text-error">{{ data.proposals.lost }}</span>
                </li>
              </ul>
              <div v-if="data.proposals.lossReasons.length" class="mt-3 flex flex-wrap gap-1.5">
                <UBadge
                  v-for="l in data.proposals.lossReasons"
                  :key="l.reason"
                  :label="`${proposalLostReasonLabels[l.reason]}: ${l.count}`"
                  color="error"
                  variant="subtle"
                  size="sm"
                />
              </div>
            </template>
          </section>

          <!-- Clientes que mais compraram -->
          <section class="rounded-2xl bg-default p-6 ring ring-default" data-testid="dash-customers">
            <h3 class="text-lg font-bold text-highlighted">
              Quem mais comprou
            </h3>
            <p class="text-sm text-muted">
              {{ int(data.sales.customers) }} clientes compraram no período
            </p>
            <p v-if="!data.topCustomers.length" class="mt-6 text-sm text-muted">
              Nenhuma venda no período.
            </p>
            <ol v-else class="mt-4 space-y-2.5">
              <li v-for="(c, i) in data.topCustomers" :key="c.id ?? i" class="flex items-center gap-3 text-sm">
                <span class="flex size-7 shrink-0 items-center justify-center rounded-lg bg-elevated text-xs font-bold text-muted">{{ i + 1 }}</span>
                <NuxtLink v-if="c.id" :to="`/app/customers/${c.id}`" class="min-w-0 flex-1 truncate text-highlighted hover:underline">{{ c.name }}</NuxtLink>
                <span v-else class="min-w-0 flex-1 truncate text-highlighted">{{ c.name }}</span>
                <span class="shrink-0 font-semibold tabular-nums text-highlighted">{{ formatMoney(c.total) }}</span>
              </li>
            </ol>
          </section>
        </div>

        <!-- Por fruta -->
        <section v-if="data" class="rounded-2xl bg-default ring ring-default" data-testid="dash-products">
          <div class="p-6 pb-2">
            <h3 class="text-lg font-bold text-highlighted">
              Por fruta
            </h3>
            <p class="text-sm text-muted">
              Vendas, compras e perdas no período, e o estoque de agora
            </p>
          </div>
          <p v-if="!tableRows.length" class="px-6 pb-6 text-sm text-muted">
            Nenhum movimento no período.
          </p>
          <div v-else class="overflow-x-auto">
            <table class="w-full min-w-[44rem] text-sm">
              <thead>
                <tr class="border-b border-default text-left text-xs uppercase tracking-wider text-muted">
                  <th class="px-6 py-2 font-semibold">
                    Produto
                  </th>
                  <th class="px-3 py-2 text-right font-semibold">
                    Vendas
                  </th>
                  <th class="px-3 py-2 text-right font-semibold">
                    Vendido
                  </th>
                  <th class="px-3 py-2 text-right font-semibold">
                    Comprado
                  </th>
                  <th class="px-3 py-2 text-right font-semibold">
                    Perdido
                  </th>
                  <th class="px-6 py-2 text-right font-semibold">
                    Em estoque
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y divide-default">
                <tr v-for="p in tableRows" :key="p.id">
                  <td class="px-6 py-2.5">
                    <span class="font-semibold text-highlighted">{{ p.name }}</span>
                    <span v-if="p.variety" class="ml-1 text-muted">{{ p.variety }}</span>
                    <UTooltip v-if="!p.hasWeight" text="Sem peso médio no cadastro: o kg conta 0">
                      <UIcon name="i-lucide-scale" class="ml-1 size-3.5 text-warning" />
                    </UTooltip>
                  </td>
                  <td class="px-3 py-2.5 text-right tabular-nums text-highlighted">
                    {{ formatMoney(p.salesValue) }}
                  </td>
                  <td class="px-3 py-2.5 text-right tabular-nums text-muted">
                    {{ formatQuantity(p.salesQty) }} {{ stockUnitShort[p.stockUnit as keyof typeof stockUnitShort] ?? p.stockUnit }}
                  </td>
                  <td class="px-3 py-2.5 text-right tabular-nums text-muted">
                    {{ formatQuantity(p.purchasesQty) }}
                  </td>
                  <td class="px-3 py-2.5 text-right tabular-nums" :class="num(p.lossesQty) ? 'text-error' : 'text-muted'">
                    {{ formatQuantity(p.lossesQty) }}
                  </td>
                  <td class="px-6 py-2.5 text-right tabular-nums text-muted">
                    <template v-if="p.stockLots">
                      {{ formatQuantity(p.stockQty) }} <span class="text-xs">({{ p.stockLots }} {{ p.stockLots === 1 ? 'lote' : 'lotes' }})</span>
                    </template>
                    <template v-else>
                      —
                    </template>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>
    </template>
  </UDashboardPanel>
</template>
