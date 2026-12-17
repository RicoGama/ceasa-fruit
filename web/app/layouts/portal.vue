<script setup lang="ts">
import type { NavigationMenuItem, DropdownMenuItem } from '@nuxt/ui'

// Layout da área do cliente: menu lateral (no celular, um menu que abre) com
// o cartão do cliente, o catálogo, as cotações e os pedidos, e quem está
// logado embaixo. O conteúdo de cada página vem no painel ao lado.
const brand = useRuntimeConfig().public.brand
const portal = usePortalStore()
const cart = usePortalCartStore()
const route = useRoute()
const open = ref(false)
const money = (v: number) => v.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const customerName = computed(() => portal.me?.customer.tradeName || portal.me?.customer.name || '')
const initials = computed(() => customerName.value.split(/\s+/).filter(Boolean).slice(0, 2).map(w => w[0]!.toUpperCase()).join(''))

const links = computed<NavigationMenuItem[]>(() => [
  { label: 'Catálogo', icon: 'i-lucide-shopping-basket', to: '/portal/produtos', trailingIcon: 'i-lucide-chevron-right' },
  { label: 'Minhas cotações', icon: 'i-lucide-clipboard-list', to: '/portal/pedidos' },
  { label: 'Meus pedidos', icon: 'i-lucide-truck', to: '/portal/compras' },
])
const menu = computed<DropdownMenuItem[][]>(() => [
  [{ label: portal.me?.account.email ?? '', type: 'label' }],
  [{ label: 'Meus dados', icon: 'i-lucide-id-card', to: '/portal/meus-dados' }],
  [{ label: 'Sair', icon: 'i-lucide-log-out', color: 'error', onSelect: () => portal.logout() }],
])
const menuUi = {
  link: 'px-2.5 py-2.5 text-sm font-semibold rounded-xl',
  linkLeadingIcon: 'size-5',
}

// Título da página no topo (o caminho dentro da área do cliente).
const pageTitle = computed(() => {
  const p = route.path
  if (p.startsWith('/portal/produtos')) return 'Catálogo'
  if (p === '/portal/pedido') return 'Minha cotação'
  if (p.startsWith('/portal/pedidos')) return 'Minhas cotações'
  if (p.startsWith('/portal/compras')) return 'Meus pedidos'
  if (p.startsWith('/portal/meus-dados')) return 'Meus dados'
  return 'Início'
})
// No catálogo em tela larga a cotação já aparece ao lado: a barra de baixo é para o resto.
const showCartBar = computed(() => cart.count && route.path !== '/portal/pedido')
</script>

<template>
  <UDashboardGroup unit="rem" class="bg-canvas">
    <UDashboardSidebar
      id="portal"
      v-model:open="open"
      :default-size="17"
      class="bg-default"
      :ui="{ header: 'h-auto flex-col items-stretch gap-4 py-5', footer: 'border-t border-default py-3' }"
    >
      <template #header>
        <NuxtLink to="/portal/produtos" class="flex justify-center rounded-xl px-1 dark:bg-white dark:py-1.5">
          <img :src="brand.logo" :alt="brand.name" class="h-14 w-auto object-contain">
        </NuxtLink>
        <div class="flex items-center gap-3 rounded-xl border border-default bg-canvas/60 p-3" data-testid="portal-customer-card">
          <span class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-accent-soft text-brand-800 dark:text-brand-200">
            <UIcon name="i-lucide-shopping-basket" class="size-5" />
          </span>
          <span class="min-w-0 flex-1">
            <span class="block truncate text-sm font-bold text-highlighted">{{ customerName }}</span>
            <span class="block truncate text-xs text-muted">{{ cart.store ? `Loja ${cart.store.name}` : `Cliente da ${portal.me?.company ?? brand.name}` }}</span>
          </span>
        </div>
      </template>

      <template #default>
        <p class="px-2.5 pt-2 text-[11px] font-bold uppercase tracking-[0.12em] text-dimmed">
          Área do cliente
        </p>
        <UNavigationMenu :items="links" orientation="vertical" :ui="menuUi" data-testid="portal-nav" />
      </template>

      <template #footer>
        <UDropdownMenu :items="menu" :content="{ align: 'start', side: 'top' }" :ui="{ content: 'w-(--reka-dropdown-menu-trigger-width)' }">
          <button type="button" class="flex w-full items-center gap-3 rounded-xl p-2 text-left hover:bg-elevated/60" data-testid="portal-user-menu">
            <span class="flex size-9 shrink-0 items-center justify-center rounded-full bg-primary text-xs font-bold text-inverted">{{ initials }}</span>
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm font-semibold text-highlighted">{{ portal.me?.account.name }}</span>
              <span class="block truncate text-xs text-muted">Comprador · {{ customerName }}</span>
            </span>
            <UIcon name="i-lucide-chevrons-up-down" class="size-4 shrink-0 text-dimmed" />
          </button>
        </UDropdownMenu>
      </template>
    </UDashboardSidebar>

    <UDashboardPanel id="portal-main">
      <template #header>
        <UDashboardNavbar :ui="{ root: 'bg-default/80 backdrop-blur' }">
          <template #title>
            <span class="flex items-center gap-2 text-sm">
              <span class="hidden text-muted sm:inline">Área do cliente</span>
              <UIcon name="i-lucide-chevron-right" class="hidden size-4 text-dimmed sm:inline" />
              <span class="font-semibold text-highlighted">{{ pageTitle }}</span>
            </span>
          </template>
        </UDashboardNavbar>
      </template>

      <template #body>
        <div class="mx-auto w-full max-w-7xl">
          <slot />
        </div>
      </template>

      <template #footer>
        <div v-if="showCartBar" class="border-t border-default bg-default/95 backdrop-blur" :class="{ 'lg:hidden': route.path.startsWith('/portal/produtos') }" data-testid="portal-cart-bar">
          <div class="mx-auto flex w-full max-w-7xl items-center gap-3 px-4 py-3">
            <div class="min-w-0 flex-1 text-sm">
              <p class="font-medium text-highlighted">
                Minha cotação: {{ cart.count === 1 ? '1 item' : `${cart.count} itens` }}
              </p>
              <p class="truncate text-muted">
                {{ money(cart.estimated) }}<template v-if="cart.unpriced">
                  + {{ cart.unpriced }} a confirmar
                </template>
              </p>
            </div>
            <UButton label="Ver cotação" icon="i-lucide-shopping-basket" to="/portal/pedido" data-testid="portal-cart-open" />
          </div>
        </div>
      </template>
    </UDashboardPanel>
  </UDashboardGroup>
</template>
