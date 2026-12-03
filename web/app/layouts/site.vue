<script setup lang="ts">
// Layout do site institucional (endereço principal): cabeçalho com o menu e
// "Minha cotação", e o rodapé. Sempre no tema claro, como o layout do designer.
const brand = useRuntimeConfig().public.brand
const year = new Date().getFullYear()
const menuOpen = ref(false)
const route = useRoute()
watch(() => route.fullPath, () => { menuOpen.value = false })

// Itens sem destino ainda (páginas a fazer) aparecem como "em breve".
const nav: { label: string, to?: string }[] = [
  { label: 'Produtos', to: '/#produtos' },
  { label: 'Faisão Select', to: '/#faisao-select' },
  { label: 'Para supermercados', to: '/#supermercados' },
  { label: 'Empresa' },
  { label: 'Conteúdos' },
]

// "Minha cotação": o pedido em montagem do cliente logado na área do cliente.
const portal = usePortalStore()
const cart = usePortalCartStore()
onMounted(() => { if (!portal.loaded) portal.fetchMe() })
const cartCount = computed(() => portal.isLoggedIn ? cart.count : 0)
</script>

<template>
  <div class="min-h-dvh bg-white font-sans text-site-ink antialiased">
    <header class="sticky top-0 z-30 border-b border-black/5 bg-white/95 backdrop-blur">
      <div class="mx-auto flex h-20 max-w-7xl items-center gap-6 px-5 sm:px-8 lg:px-10">
        <NuxtLink to="/" class="shrink-0" aria-label="Irmãos Faisão — início">
          <img :src="brand.logo" :alt="brand.name" class="h-12 w-auto sm:h-14">
        </NuxtLink>
        <nav class="ml-auto hidden items-center gap-7 text-sm font-medium text-site-ink/85 lg:flex" aria-label="Principal">
          <SiteLink v-for="n in nav" :key="n.label" :to="n.to" class="hover:text-site-red">
            {{ n.label }}
          </SiteLink>
        </nav>
        <div class="ml-auto flex items-center gap-3 lg:ml-0 lg:border-l lg:border-black/10 lg:pl-6">
          <NuxtLink to="/portal/pedido" class="flex items-center gap-2 text-sm font-medium text-site-ink/85 hover:text-site-red" data-testid="site-cart">
            <span class="hidden sm:inline">Minha cotação</span>
            <UIcon name="i-lucide-clipboard-list" class="size-5 sm:hidden" />
            <span class="grid size-6 place-items-center rounded-full bg-site-green text-xs font-semibold text-white">{{ cartCount }}</span>
          </NuxtLink>
          <button
            type="button"
            class="grid size-10 place-items-center rounded-md text-site-ink lg:hidden"
            :aria-expanded="menuOpen"
            aria-label="Abrir o menu"
            @click="menuOpen = !menuOpen"
          >
            <UIcon :name="menuOpen ? 'i-lucide-x' : 'i-lucide-menu'" class="size-6" />
          </button>
        </div>
      </div>
      <nav v-if="menuOpen" class="border-t border-black/5 bg-white px-5 pb-5 pt-2 lg:hidden" aria-label="Principal">
        <SiteLink v-for="n in nav" :key="n.label" :to="n.to" class="flex w-full justify-between border-b border-black/5 py-3 text-base font-medium">
          {{ n.label }}<span v-if="!n.to" class="text-xs font-normal text-site-ink/50">em breve</span>
        </SiteLink>
        <NuxtLink to="/portal" class="mt-4 flex items-center gap-2 text-sm font-semibold text-site-green">
          <UIcon name="i-lucide-log-in" class="size-4" /> Área do cliente
        </NuxtLink>
      </nav>
    </header>

    <main>
      <slot />
    </main>

    <footer class="bg-site-foot">
      <div class="mx-auto grid max-w-7xl gap-10 px-5 py-14 sm:px-8 md:grid-cols-[1.4fr_1fr_1fr] lg:px-10">
        <div>
          <img :src="brand.logo" :alt="brand.name" class="h-14 w-auto">
          <p class="mt-5 text-sm leading-relaxed text-site-ink/70">
            Frutas frescas<br>para o seu negócio.
          </p>
        </div>
        <div>
          <p class="font-display text-sm font-bold">
            Explore
          </p>
          <ul class="mt-4 space-y-3 text-sm text-site-ink/80">
            <li><SiteLink to="/#produtos" class="hover:text-site-red">Catálogo de produtos</SiteLink></li>
            <li><SiteLink to="/#faisaozinho" class="hover:text-site-red">Maçãs Faisãozinho</SiteLink></li>
            <li><SiteLink to="/#faisao-select" class="hover:text-site-red">Faisão Select</SiteLink></li>
            <li><SiteLink>Qualidade e origem</SiteLink></li>
          </ul>
        </div>
        <div>
          <p class="font-display text-sm font-bold">
            Converse
          </p>
          <ul class="mt-4 space-y-3 text-sm text-site-ink/80">
            <li><SiteLink to="/#supermercados" class="hover:text-site-red">Fornecimento para supermercados</SiteLink></li>
            <li><SiteLink to="/portal/pedido" class="hover:text-site-red">Preparar uma cotação</SiteLink></li>
            <li><SiteLink to="/portal" class="hover:text-site-red">Área do cliente</SiteLink></li>
            <li><SiteLink>Instagram</SiteLink></li>
          </ul>
        </div>
      </div>
      <div class="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 border-t border-black/10 px-5 py-6 text-xs text-site-ink/60 sm:px-8 lg:px-10">
        <p>© {{ year }} {{ brand.name }}. Mix e condições sujeitos à validação comercial.</p>
        <div class="flex gap-6">
          <SiteLink>Privacidade</SiteLink>
          <SiteLink>Mapa do site</SiteLink>
        </div>
      </div>
    </footer>
  </div>
</template>
