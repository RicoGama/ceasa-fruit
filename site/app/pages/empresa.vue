<script setup lang="ts">
// Página "Empresa", conforme o layout do designer: a marca institucional e a
// linha premium (Faisão Select, "por Irmãos Faisão").
const title = 'A empresa — Irmãos Faisão Frutícola'
const description = 'Irmãos Faisão: frutas com foco no seu negócio. A marca institucional reúne o fornecimento de frutas frescas e ovos; a Faisão Select apresenta a proposta premium.'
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
            A empresa
          </p>
          <h1 class="mt-5 font-display text-4xl font-extrabold leading-[1.05] tracking-tight sm:text-5xl lg:text-6xl">
            Irmãos Faisão.<br>
            Frutas com<br>
            foco no seu negócio.
          </h1>
        </div>
        <p class="max-w-sm text-base leading-relaxed text-site-ink/65">
          A marca institucional reúne o fornecimento de frutas frescas e ovos. A Faisão Select apresenta a proposta de produtos premium.
        </p>
      </div>
    </section>

    <div class="mx-auto max-w-7xl px-5 sm:px-8 lg:px-10">
      <img src="/site/frutas-caixotes.webp" alt="Caixas com laranjas, peras, maçãs e uvas no depósito" class="aspect-[16/9] w-full object-cover sm:aspect-[3/1]" fetchpriority="high">
    </div>

    <!-- Um portfólio, duas apresentações -->
    <section class="mx-auto grid max-w-7xl items-center gap-12 px-5 py-20 sm:px-8 lg:grid-cols-2 lg:px-10 lg:py-28">
      <div>
        <h2 class="font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
          Um portfólio.<br>Duas apresentações.
        </h2>
        <p class="mt-6 max-w-md text-sm leading-relaxed text-site-ink/65 sm:text-base">
          A empresa mantém sua identidade original. A linha premium ganha uma assinatura própria, com o vínculo “Por Irmãos Faisão”.
        </p>
        <NuxtLink to="/produtos" class="group mt-8 inline-flex items-center gap-10 bg-site-red px-6 py-4 text-sm font-bold text-white transition hover:bg-[#961a23]">
          Explorar produtos
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
        </NuxtLink>
      </div>
      <div class="flex flex-col items-start gap-12 sm:items-center">
        <img src="/logo.webp" alt="Irmãos Faisão Frutícola" class="h-28 w-auto sm:h-32" loading="lazy">
        <NuxtLink to="/faisao-select" aria-label="Conhecer a Faisão Select">
          <img src="/site/faisao-select-cor.webp" alt="Faisão Select — por Irmãos Faisão" class="h-24 w-auto sm:h-28" width="464" height="172" loading="lazy">
        </NuxtLink>
      </div>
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
