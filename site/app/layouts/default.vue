<script setup lang="ts">
// Cabeçalho com o menu, "Minha cotação" e a Área do cliente (sempre à
// vista, em qualquer tela), e o rodapé.
const portalUrl = useRuntimeConfig().public.portalUrl
const year = new Date().getFullYear()
const menuOpen = ref(false)
const route = useRoute()
watch(() => route.fullPath, () => { menuOpen.value = false })
const quote = useQuote()

// Itens sem destino ainda (páginas a fazer) aparecem como "em breve".
const nav: { label: string, to?: string }[] = [
  { label: 'Produtos', to: '/produtos' },
  { label: 'Faisão Select', to: '/faisao-select' },
  { label: 'Para supermercados', to: '/supermercados' },
  { label: 'Empresa', to: '/empresa' },
  { label: 'Conteúdos', to: '/conteudos' },
]
const active = (to?: string) => !!to && !to.includes('#') && route.path.startsWith(to)
</script>

<template>
  <div class="min-h-dvh bg-white font-sans text-site-ink antialiased">
    <header class="sticky top-0 z-30 border-b border-black/5 bg-white/95 backdrop-blur">
      <div class="mx-auto flex h-20 max-w-7xl items-center gap-3 px-4 sm:gap-6 sm:px-8 lg:px-10">
        <NuxtLink to="/" class="shrink-0" aria-label="Irmãos Faisão — início">
          <img src="/logo.webp" alt="Irmãos Faisão Frutícola" class="h-10 w-auto min-[360px]:h-12 sm:h-14">
        </NuxtLink>
        <nav class="ml-auto hidden items-center gap-7 text-sm font-medium text-site-ink/85 lg:flex" aria-label="Principal">
          <SiteLink v-for="n in nav" :key="n.label" :to="n.to" class="hover:text-site-red" :class="{ 'text-site-red': active(n.to) }">
            {{ n.label }}
          </SiteLink>
        </nav>
        <div class="ml-auto flex items-center gap-2 sm:gap-3 lg:ml-0 lg:border-l lg:border-black/10 lg:pl-6">
          <NuxtLink to="/cotacao" class="flex items-center gap-2 text-sm font-medium text-site-ink/85 hover:text-site-red" data-testid="site-quote">
            <span class="hidden sm:inline">Minha cotação</span>
            <UIcon name="i-lucide-clipboard-list" class="size-5 sm:hidden" />
            <ClientOnly>
              <span class="grid size-6 place-items-center rounded-full bg-site-green text-xs font-semibold text-white" data-testid="site-quote-count">{{ quote.count.value }}</span>
              <template #fallback>
                <span class="grid size-6 place-items-center rounded-full bg-site-green text-xs font-semibold text-white">0</span>
              </template>
            </ClientOnly>
          </NuxtLink>
          <!-- Área do cliente: sempre à vista (no celular, só o ícone). -->
          <a
            :href="portalUrl"
            class="flex h-10 items-center gap-2 border border-site-green px-3 text-sm font-semibold text-site-green transition-colors hover:bg-site-green hover:text-white sm:h-11 sm:px-4"
            aria-label="Área do cliente"
            data-testid="site-portal"
          >
            <UIcon name="i-lucide-user-round" class="size-4" />
            <span class="hidden sm:inline">Área do cliente</span>
          </a>
          <button type="button" class="grid size-10 place-items-center rounded-md lg:hidden" :aria-expanded="menuOpen" aria-label="Abrir o menu" @click="menuOpen = !menuOpen">
            <UIcon :name="menuOpen ? 'i-lucide-x' : 'i-lucide-menu'" class="size-6" />
          </button>
        </div>
      </div>
      <nav v-if="menuOpen" class="border-t border-black/5 bg-white px-5 pb-5 pt-2 lg:hidden" aria-label="Principal">
        <SiteLink v-for="n in nav" :key="n.label" :to="n.to" class="flex w-full justify-between border-b border-black/5 py-3 text-base font-medium">
          {{ n.label }}<span v-if="!n.to" class="text-xs font-normal text-site-ink/50">em breve</span>
        </SiteLink>
      </nav>
    </header>

    <main>
      <slot />
    </main>

    <footer class="bg-site-foot">
      <div class="mx-auto grid max-w-7xl gap-10 px-5 py-14 sm:px-8 md:grid-cols-[1.4fr_1fr_1fr] lg:px-10">
        <div>
          <img src="/logo.webp" alt="Irmãos Faisão Frutícola" class="h-14 w-auto">
          <p class="mt-5 text-sm leading-relaxed text-site-ink/70">
            Frutas frescas<br>para o seu negócio.
          </p>
        </div>
        <div>
          <p class="font-display text-sm font-bold">
            Explore
          </p>
          <ul class="mt-4 space-y-3 text-sm text-site-ink/80">
            <li><SiteLink to="/produtos" class="hover:text-site-red">Catálogo de produtos</SiteLink></li>
            <li><SiteLink to="/#faisaozinho" class="hover:text-site-red">Maçãs Faisãozinho</SiteLink></li>
            <li><SiteLink to="/faisao-select" class="hover:text-site-red">Faisão Select</SiteLink></li>
            <li><SiteLink>Qualidade e origem</SiteLink></li>
          </ul>
        </div>
        <div>
          <p class="font-display text-sm font-bold">
            Converse
          </p>
          <ul class="mt-4 space-y-3 text-sm text-site-ink/80">
            <li><SiteLink to="/supermercados" class="hover:text-site-red">Fornecimento para supermercados</SiteLink></li>
            <li><SiteLink to="/cotacao" class="hover:text-site-red">Preparar uma cotação</SiteLink></li>
            <li><a :href="portalUrl" class="hover:text-site-red">Área do cliente</a></li>
            <li><SiteLink>Instagram</SiteLink></li>
          </ul>
        </div>
      </div>
      <div class="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-3 border-t border-black/10 px-5 py-6 text-xs text-site-ink/60 sm:px-8 lg:px-10">
        <p>© {{ year }} Irmãos Faisão Frutícola. Mix e condições sujeitos à validação comercial.</p>
        <div class="flex gap-6">
          <SiteLink>Privacidade</SiteLink>
          <SiteLink>Mapa do site</SiteLink>
        </div>
      </div>
    </footer>
  </div>
</template>
