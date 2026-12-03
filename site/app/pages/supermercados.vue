<script setup lang="ts">
// Página "Para supermercados", conforme o layout do designer: como a
// conversa de fornecimento acontece e a chamada para a Faisão Select.
const steps = [
  { n: '01', title: 'Mix e demanda', text: 'Produtos, volumes e frequência desejada.' },
  { n: '02', title: 'Padrão e operação', text: 'Seleção, embalagem, cadastro e região de entrega.' },
  { n: '03', title: 'Proposta e teste', text: 'Preço vigente, validade, pagamento e eventual piloto.' },
  { n: '04', title: 'Fornecimento e retorno', text: 'Avaliação da entrega e planejamento da próxima compra.' },
]

const title = 'Para supermercados e hortifrutis — Irmãos Faisão'
const description = 'Um fornecimento que começa pelo seu mix. Converse sobre produtos, volumes e padrão de fornecimento para construir uma proposta comercial compatível com a operação.'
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
            Para supermercados e hortifrutis
          </p>
          <h1 class="mt-5 font-display text-4xl font-extrabold leading-[1.05] tracking-tight sm:text-5xl lg:text-6xl">
            Um fornecimento<br>
            que começa<br>
            pelo seu mix.
          </h1>
        </div>
        <p class="max-w-sm text-base leading-relaxed text-site-ink/65">
          Converse sobre produtos, volumes e padrão de fornecimento para construir uma proposta comercial compatível com a operação.
        </p>
      </div>
    </section>

    <div class="mx-auto max-w-7xl px-5 sm:px-8 lg:px-10">
      <img src="/site/frutas-caixotes.webp" alt="Caixas com laranjas, peras, maçãs e uvas no depósito" class="aspect-[16/9] w-full object-cover sm:aspect-[3/1]" fetchpriority="high">
    </div>

    <!-- O que precisamos alinhar juntos -->
    <section class="mx-auto grid max-w-7xl gap-12 px-5 py-20 sm:px-8 lg:grid-cols-2 lg:px-10 lg:py-28">
      <div>
        <h2 class="font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
          O que precisamos<br>alinhar juntos.
        </h2>
        <p class="mt-6 max-w-sm text-sm leading-relaxed text-site-ink/65 sm:text-base">
          O primeiro contato já pode trazer os itens de interesse. Os próximos passos esclarecem os requisitos e as condições.
        </p>
        <NuxtLink to="/produtos" class="group mt-8 inline-flex items-center gap-10 bg-site-red px-6 py-4 text-sm font-bold text-white transition hover:bg-[#961a23]">
          Preparar uma solicitação
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
        </NuxtLink>
      </div>
      <ol class="divide-y divide-black/10 border-y border-black/10">
        <li v-for="s in steps" :key="s.n" class="flex gap-6 py-6">
          <span class="pt-1 text-xs font-medium text-site-rust">{{ s.n }}</span>
          <div>
            <p class="font-display text-lg font-bold">
              {{ s.title }}
            </p>
            <p class="mt-1 text-sm text-site-ink/65">
              {{ s.text }}
            </p>
          </div>
        </li>
      </ol>
    </section>

    <!-- Faisão Select -->
    <section class="grid lg:grid-cols-2">
      <div class="relative min-h-72 sm:min-h-96">
        <img src="/site/frutas-caixotes.webp" alt="Frutas selecionadas em caixotes" class="absolute inset-0 size-full object-cover" loading="lazy">
      </div>
      <div class="flex flex-col justify-center bg-site-green px-5 py-14 text-white sm:px-8 lg:px-16 lg:py-20">
        <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-white/80">
          Faisão Select
        </p>
        <h2 class="mt-5 font-serif text-4xl leading-tight sm:text-5xl">
          Uma possibilidade<br>para o seu varejo.
        </h2>
        <p class="mt-5 max-w-md text-sm leading-relaxed text-white/85">
          Apresente a necessidade da sua loja e conheça a proposta de um piloto premium.
        </p>
        <NuxtLink to="/faisao-select" class="group mt-8 inline-flex items-center gap-10 self-start bg-site-paper px-6 py-4 text-sm font-bold text-site-green">
          Conhecer a linha
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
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
