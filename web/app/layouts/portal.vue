<script setup lang="ts">
import type { NavigationMenuItem, DropdownMenuItem } from '@nuxt/ui'

// Layout da área do cliente: cabeçalho simples com a marca, o menu e quem
// está logado. Pensado primeiro para o celular.
const brand = useRuntimeConfig().public.brand
const portal = usePortalStore()
const customerName = computed(() => portal.me?.customer.tradeName || portal.me?.customer.name || '')

const links = computed<NavigationMenuItem[]>(() => [
  { label: 'Início', icon: 'i-lucide-house', to: '/portal', exact: true },
  { label: 'Produtos', icon: 'i-lucide-tags', to: '/portal/produtos' },
  { label: 'Minhas compras', icon: 'i-lucide-receipt', to: '/portal/compras' },
  { label: 'Meus dados', icon: 'i-lucide-id-card', to: '/portal/meus-dados' },
])
const menu = computed<DropdownMenuItem[][]>(() => [
  [{ label: portal.me?.account.email ?? '', type: 'label' }],
  [{ label: 'Meus dados', icon: 'i-lucide-id-card', to: '/portal/meus-dados' }],
  [{ label: 'Sair', icon: 'i-lucide-log-out', color: 'error', onSelect: () => portal.logout() }],
])
</script>

<template>
  <div class="flex min-h-dvh flex-col bg-default">
    <header class="sticky top-0 z-20 border-b border-default bg-default/95 backdrop-blur">
      <div class="mx-auto flex h-16 w-full max-w-5xl items-center gap-3 px-4">
        <NuxtLink to="/portal" class="flex min-w-0 items-center gap-2">
          <img :src="brand.logo" :alt="brand.name" class="h-10 w-auto">
          <span class="hidden truncate text-sm text-muted sm:inline">Área do cliente</span>
        </NuxtLink>
        <div class="ml-auto flex min-w-0 items-center gap-2">
          <UDropdownMenu :items="menu" :content="{ align: 'end' }">
            <UButton color="neutral" variant="ghost" trailing-icon="i-lucide-chevron-down" class="min-w-0" data-testid="portal-user-menu">
              <span class="flex min-w-0 flex-col items-end text-right leading-tight">
                <span class="max-w-[11rem] truncate text-sm font-medium text-highlighted sm:max-w-xs">{{ portal.me?.account.name }}</span>
                <span class="max-w-[11rem] truncate text-xs text-muted sm:max-w-xs">{{ customerName }}</span>
              </span>
            </UButton>
          </UDropdownMenu>
        </div>
      </div>
      <div class="mx-auto w-full max-w-5xl overflow-x-auto px-2">
        <UNavigationMenu :items="links" highlight class="min-w-max" />
      </div>
    </header>

    <main class="mx-auto w-full max-w-5xl flex-1 px-4 py-6">
      <slot />
    </main>

    <footer class="py-6 text-center text-xs text-muted">
      {{ portal.me?.company ?? brand.name }} · Área do cliente
    </footer>
  </div>
</template>
