<script setup lang="ts">
// Área do cliente no site: menu lateral (no celular, abre pelo botão) com o
// cartão do cliente, o catálogo, as cotações e os pedidos, e quem está logado
// embaixo. O conteúdo da página vem ao lado.
const area = useArea()
const route = useRoute()
const open = ref(false)
watch(() => route.fullPath, () => { open.value = false })

const customerName = computed(() => area.me.value?.customer.tradeName || area.me.value?.customer.name || '')
const initials = computed(() => customerName.value.split(/\s+/).filter(Boolean).slice(0, 2).map(w => w[0]!.toUpperCase()).join(''))
const links = [
  { label: 'Catálogo', icon: 'i-lucide-shopping-basket', to: '/area', exact: true },
  { label: 'Minhas cotações', icon: 'i-lucide-clipboard-list', to: '/area/cotacoes' },
  { label: 'Meus pedidos', icon: 'i-lucide-truck', to: '/area/pedidos' },
]
const isActive = (l: { to: string, exact?: boolean }) => l.exact ? route.path === l.to || route.path === '/area/cotacao' : route.path.startsWith(l.to)
const userMenu = computed(() => [
  [{ label: area.me.value?.account.email ?? '', type: 'label' as const }],
  [{ label: 'Meus dados', icon: 'i-lucide-id-card', to: '/area/dados' }],
  [{ label: 'Sair', icon: 'i-lucide-log-out', color: 'error' as const, onSelect: () => area.logout() }],
])
const title = computed(() => {
  const p = route.path
  if (p === '/area' || p === '/area/') return 'Catálogo'
  if (p === '/area/cotacao') return 'Minha cotação'
  if (p.startsWith('/area/cotacoes')) return 'Minhas cotações'
  if (p.startsWith('/area/pedidos')) return 'Meus pedidos'
  if (p.startsWith('/area/dados')) return 'Meus dados'
  return 'Área do cliente'
})
// Se o box ficar sem internet, a área do cliente continua com a última atualização.
const stale = computed(() => {
  const u = area.me.value?.updatedAt
  return u ? Date.now() - Date.parse(u) > 30 * 60_000 : false
})
const updatedAt = computed(() => area.me.value?.updatedAt ? dateTimeBR(area.me.value.updatedAt) : '')
const showCartBar = computed(() => area.count.value && route.path !== '/area/cotacao')
useHead({ meta: [{ name: 'robots', content: 'noindex' }] })
</script>

<template>
  <div class="flex min-h-dvh bg-site-foot font-sans text-site-ink antialiased">
    <!-- Menu lateral (tela larga) / gaveta (celular) -->
    <div v-if="open" class="fixed inset-0 z-30 bg-black/30 lg:hidden" @click="open = false" />
    <aside
      class="fixed inset-y-0 left-0 z-40 flex w-72 -translate-x-full flex-col border-r border-black/5 bg-white transition-transform lg:sticky lg:top-0 lg:h-dvh lg:translate-x-0"
      :class="{ 'translate-x-0': open }"
      aria-label="Menu da área do cliente"
    >
      <div class="space-y-4 px-4 pb-2 pt-5">
        <NuxtLink to="/" class="flex justify-center" aria-label="Irmãos Faisão — site">
          <img src="/logo.webp" alt="Irmãos Faisão Frutícola" class="h-14 w-auto">
        </NuxtLink>
        <div class="flex items-center gap-3 rounded-xl border border-black/5 bg-site-foot p-3" data-testid="area-customer-card">
          <span class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-site-green/10 text-site-green">
            <UIcon name="i-lucide-shopping-basket" class="size-5" />
          </span>
          <span class="min-w-0 flex-1">
            <span class="block truncate text-sm font-bold">{{ customerName }}</span>
            <span class="block truncate text-xs text-site-ink/60">{{ area.store.value ? `Loja ${area.store.value.name}` : `Cliente ${area.me.value?.company ?? ''}` }}</span>
          </span>
        </div>
      </div>
      <nav class="flex-1 space-y-1 px-3 pt-3" aria-label="Área do cliente">
        <p class="px-2.5 pb-2 text-[11px] font-bold uppercase tracking-[0.12em] text-site-ink/50">
          Área do cliente
        </p>
        <NuxtLink
          v-for="l in links"
          :key="l.to"
          :to="l.to"
          class="flex items-center gap-3 rounded-xl px-2.5 py-2.5 text-sm font-semibold transition-colors"
          :class="isActive(l) ? 'bg-site-green/10 text-site-green' : 'text-site-ink/80 hover:bg-site-foot'"
          :aria-current="isActive(l) ? 'page' : undefined"
          data-testid="area-nav"
        >
          <UIcon :name="l.icon" class="size-5" />
          <span class="flex-1">{{ l.label }}</span>
          <UIcon v-if="isActive(l)" name="i-lucide-chevron-right" class="size-4" />
        </NuxtLink>
      </nav>
      <div class="border-t border-black/5 p-3">
        <UDropdownMenu :items="userMenu" :content="{ align: 'start', side: 'top' }" :ui="{ content: 'w-64' }">
          <button type="button" class="flex w-full items-center gap-3 rounded-xl p-2 text-left hover:bg-site-foot" data-testid="area-user-menu">
            <span class="flex size-9 shrink-0 items-center justify-center rounded-full bg-site-green text-xs font-bold text-white">{{ initials }}</span>
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm font-semibold">{{ area.me.value?.account.name }}</span>
              <span class="block truncate text-xs text-site-ink/60">Comprador · {{ customerName }}</span>
            </span>
            <UIcon name="i-lucide-chevrons-up-down" class="size-4 shrink-0 text-site-ink/40" />
          </button>
        </UDropdownMenu>
      </div>
    </aside>

    <div class="flex min-w-0 flex-1 flex-col">
      <header class="sticky top-0 z-20 flex h-16 items-center gap-3 border-b border-black/5 bg-white/90 px-4 backdrop-blur sm:px-6">
        <button type="button" class="grid size-10 place-items-center rounded-md lg:hidden" aria-label="Abrir o menu" @click="open = true">
          <UIcon name="i-lucide-menu" class="size-6" />
        </button>
        <p class="flex min-w-0 items-center gap-2 text-sm">
          <span class="hidden text-site-ink/60 sm:inline">Área do cliente</span>
          <UIcon name="i-lucide-chevron-right" class="hidden size-4 text-site-ink/30 sm:inline" />
          <span class="truncate font-semibold">{{ title }}</span>
        </p>
        <NuxtLink to="/" class="ml-auto hidden text-sm text-site-ink/60 hover:text-site-red sm:inline">Voltar ao site</NuxtLink>
      </header>

      <div v-if="stale" class="border-b border-amber-200 bg-amber-50 px-4 py-2 text-center text-xs text-amber-900 sm:px-6" data-testid="area-stale">
        Preços e pedidos atualizados pela última vez em {{ updatedAt }}. As cotações que você enviar chegam ao comercial assim que a conexão voltar.
      </div>

      <main class="mx-auto w-full max-w-7xl flex-1 px-4 py-6 sm:px-6 lg:py-8">
        <slot />
      </main>

      <div v-if="showCartBar" class="sticky bottom-0 z-20 border-t border-black/5 bg-white/95 backdrop-blur" :class="{ 'lg:hidden': route.path === '/area' }" data-testid="area-cart-bar">
        <div class="mx-auto flex w-full max-w-7xl items-center gap-3 px-4 py-3 sm:px-6">
          <div class="min-w-0 flex-1 text-sm">
            <p class="font-semibold">
              Minha cotação: {{ area.count.value === 1 ? '1 item' : `${area.count.value} itens` }}
            </p>
            <p class="truncate text-site-ink/60">
              {{ money(area.estimated.value) }}<template v-if="area.unpriced.value">
                + {{ area.unpriced.value }} a confirmar
              </template>
            </p>
          </div>
          <UButton label="Ver cotação" icon="i-lucide-shopping-basket" color="neutral" class="bg-site-green text-white hover:bg-site-green/90" to="/area/cotacao" />
        </div>
      </div>
    </div>
  </div>
</template>
