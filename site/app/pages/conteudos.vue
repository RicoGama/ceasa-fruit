<script setup lang="ts">
// Página "Conteúdos", conforme o layout do designer: guias para quem compra.
// Guia novo: acrescente na lista. Enquanto o guia não tiver página (to), o
// "Ler guia" aparece como "em breve".
const guides: { kicker: string, title: string, image: string, alt: string, to?: string }[] = [
  {
    kicker: 'Guia para compradores',
    title: 'Como organizar uma cotação de frutas',
    image: '/site/frutas-caixotes.webp',
    alt: 'Caixas com laranjas, peras, maçãs e uvas',
  },
  {
    kicker: 'Guia para compradores',
    title: 'O que observar na seleção dos produtos',
    image: '/site/frutas-caixotes.webp',
    alt: 'Frutas selecionadas em caixotes',
  },
]

const title = 'Conteúdos — Irmãos Faisão'
const description = 'Informação para comprar melhor: guias objetivos para organizar a cotação, entender a seleção e alinhar o fornecimento.'
useSeoMeta({
  title, description,
  ogTitle: title, ogDescription: description, ogType: 'website', ogLocale: 'pt_BR', ogImage: '/site/frutas-caixotes.webp',
})
</script>

<template>
  <div>
    <!-- Abertura -->
    <section class="bg-site-paper">
      <div class="mx-auto flex max-w-7xl flex-col gap-8 px-5 py-14 sm:px-8 lg:flex-row lg:items-end lg:justify-between lg:px-10 lg:py-20">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Conteúdos
          </p>
          <h1 class="mt-5 font-display text-4xl font-extrabold leading-[1.05] tracking-tight sm:text-5xl lg:text-6xl">
            Informação para<br>
            comprar melhor.
          </h1>
        </div>
        <p class="max-w-sm text-base leading-relaxed text-site-ink/65">
          Guias objetivos para organizar a cotação, entender a seleção e alinhar o fornecimento.
        </p>
      </div>
    </section>

    <!-- Guias -->
    <section class="mx-auto grid max-w-7xl gap-14 px-5 py-20 sm:px-8 md:grid-cols-2 md:gap-10 lg:px-10 lg:py-24">
      <article v-for="g in guides" :key="g.title" data-testid="site-guide">
        <img :src="g.image" :alt="g.alt" class="aspect-[9/4] w-full object-cover" loading="lazy">
        <p class="mt-6 text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
          {{ g.kicker }}
        </p>
        <h2 class="mt-3 font-display text-2xl font-extrabold leading-tight tracking-tight sm:text-3xl">
          {{ g.title }}
        </h2>
        <SiteLink :to="g.to" arrow class="mt-5 text-sm font-bold text-site-ink hover:text-site-red">
          Ler guia
        </SiteLink>
      </article>
    </section>

    <!-- Próximo passo -->
    <section class="bg-site-green text-white">
      <div class="mx-auto flex max-w-7xl flex-col gap-8 px-5 py-16 sm:px-8 lg:flex-row lg:items-center lg:justify-between lg:px-10 lg:py-20">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-[#e2b98a]">
            Próximo passo
          </p>
          <h2 class="mt-4 font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
            Vamos conversar sobre<br class="hidden sm:block"> o seu fornecimento?
          </h2>
          <p class="mt-4 max-w-xl text-sm leading-relaxed text-white/85">
            Escolha os produtos e prepare uma solicitação com as necessidades do seu negócio.
          </p>
        </div>
        <NuxtLink to="/produtos" class="group inline-flex shrink-0 items-center gap-10 self-start bg-site-paper px-6 py-4 text-sm font-bold text-site-green lg:self-auto">
          Montar solicitação
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
        </NuxtLink>
      </div>
    </section>
  </div>
</template>
