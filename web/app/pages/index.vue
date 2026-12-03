<script setup lang="ts">
// Site institucional da Irmãos Faisão (endereço principal), conforme o
// layout do designer. O sistema interno fica em /app e a área do cliente em
// /portal. A página é gerada no build (HTML pronto, bom para o Google).
definePageMeta({ layout: 'site', colorMode: 'light' })

const title = 'Irmãos Faisão — Frutas para abastecer o seu negócio'
const description = 'Frutas, exóticas e ovos com uma proposta de fornecimento alinhada ao seu mix. Monte a sua cotação com a Irmãos Faisão Frutícola.'
useSeoMeta({
  title, description,
  ogTitle: title, ogDescription: description, ogType: 'website', ogLocale: 'pt_BR', ogImage: '/site/frutas-caixotes.webp',
})

const steps = [
  { n: '01', title: 'Escolha o mix', text: 'Selecione os produtos de interesse.' },
  { n: '02', title: 'Alinhe a necessidade', text: 'Informe região, volume e frequência desejada.' },
  { n: '03', title: 'Converse sobre a proposta', text: 'Defina especificações e condições antes de confirmar o pedido.' },
]
const catalog = [
  { label: 'Frutas', to: '/portal/produtos' },
  { label: 'Frutas exóticas', to: '/portal/produtos' },
  { label: 'Ovos', to: '/portal/produtos' },
]
</script>

<template>
  <div>
    <!-- Abertura -->
    <section class="grid lg:min-h-[34rem] lg:grid-cols-2">
      <div class="flex flex-col justify-center px-5 py-14 sm:px-8 lg:py-20 lg:pl-[max(2.5rem,calc((100vw-80rem)/2+2.5rem))] lg:pr-12">
        <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
          Frutícola Irmãos Faisão
        </p>
        <h1 class="mt-5 font-display text-5xl font-extrabold leading-[1.02] tracking-tight text-site-ink sm:text-6xl">
          Frutas para abastecer o<br>
          <span class="font-serif text-[1.08em] font-normal italic tracking-normal">seu negócio.</span>
        </h1>
        <p class="mt-6 max-w-md text-base leading-relaxed text-site-ink/70 sm:text-lg">
          Frutas frescas com uma proposta de fornecimento alinhada ao seu mix.
        </p>
        <div class="mt-8 flex flex-wrap items-center gap-x-8 gap-y-4">
          <NuxtLink to="/#produtos" class="group inline-flex items-center gap-10 bg-site-red px-6 py-4 text-sm font-bold text-white transition hover:bg-[#961a23]">
            Explorar produtos
            <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
          </NuxtLink>
          <SiteLink to="/#supermercados" arrow class="text-sm font-bold text-site-green hover:text-site-red">
            Para supermercados
          </SiteLink>
        </div>
        <p class="mt-8 text-xs text-site-ink/55">
          Catálogo de frutas e ovos. Preços e disponibilidade na cotação.
        </p>
      </div>
      <div class="relative min-h-72 sm:min-h-96 lg:min-h-0">
        <img src="/site/frutas-caixotes.webp" alt="Caixas com maçãs, peras e uvas" class="absolute inset-0 size-full object-cover" fetchpriority="high">
        <p class="absolute bottom-6 left-6 bg-white/90 px-4 py-3 text-xs leading-relaxed text-site-ink/80 shadow-sm sm:bottom-8 sm:left-8">
          Do mix à proposta comercial.<br>Uma conversa começa por aqui.
        </p>
      </div>
    </section>

    <!-- Portfólio -->
    <section id="produtos" class="mx-auto max-w-7xl scroll-mt-24 px-5 py-20 sm:px-8 lg:px-10 lg:py-28">
      <div class="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Nosso portfólio
          </p>
          <h2 class="mt-4 font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
            O que o seu negócio<br class="hidden sm:block"> precisa abastecer?
          </h2>
        </div>
        <p class="max-w-sm text-sm leading-relaxed text-site-ink/65">
          Explore o catálogo, selecione os itens e conte para a gente sobre volume e frequência.
        </p>
      </div>
      <div class="mt-12 grid items-center gap-10 lg:grid-cols-2 lg:gap-16">
        <img src="/site/caixas-portfolio.webp" alt="Laranjas, peras, uvas e maçãs em caixas no depósito" class="aspect-[7/4] w-full object-cover" loading="lazy">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Conheça o catálogo
          </p>
          <h3 class="mt-4 font-display text-2xl font-extrabold tracking-tight sm:text-3xl">
            Frutas, exóticas e ovos
          </h3>
          <p class="mt-4 max-w-md text-sm leading-relaxed text-site-ink/65">
            Monte a sua cotação com os itens de interesse. Preço, apresentação e disponibilidade são confirmados pelo comercial.
          </p>
          <div class="mt-8 flex flex-wrap gap-x-8 gap-y-3">
            <SiteLink v-for="c in catalog" :key="c.label" :to="c.to" arrow class="text-sm font-bold text-site-green hover:text-site-red">
              {{ c.label }}
            </SiteLink>
          </div>
        </div>
      </div>
    </section>

    <!-- Maçãs Faisãozinho -->
    <section id="faisaozinho" class="mx-auto max-w-7xl scroll-mt-24 px-5 sm:px-8 lg:px-10">
      <div class="grid items-center gap-8 rounded-2xl bg-site-cream px-6 py-10 sm:px-12 md:grid-cols-[1fr_auto] lg:px-20">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Maçãs Faisãozinho
          </p>
          <h2 class="mt-4 font-display text-3xl font-extrabold tracking-tight text-site-green sm:text-4xl">
            Do pomar à sua loja
          </h2>
          <p class="mt-3 max-w-md text-sm leading-relaxed text-site-ink/80">
            Maçãs pequenas em pacotes de 850 g e uma nova embalagem que conta a viagem do nosso mascote.
          </p>
          <SiteLink class="mt-6 inline-flex rounded-md bg-site-red px-5 py-3 text-sm font-bold text-white" arrow>
            Conhecer Maçãs Faisãozinho
          </SiteLink>
        </div>
        <img src="/site/macas-faisaozinho.webp" alt="Pacote de 850 g das Maçãs Faisãozinho" class="mx-auto h-44 w-auto drop-shadow-md sm:h-52 md:mr-16" loading="lazy">
      </div>
    </section>

    <!-- Faisão Select -->
    <section id="faisao-select" class="mt-20 grid scroll-mt-24 lg:mt-28 lg:grid-cols-2">
      <div class="relative min-h-72 sm:min-h-96">
        <img src="/site/frutas-caixotes.webp" alt="Frutas selecionadas em caixotes" class="absolute inset-0 size-full object-cover object-bottom" loading="lazy">
      </div>
      <div class="bg-site-green px-5 py-14 text-white sm:px-8 lg:px-24 lg:py-20">
        <img src="/site/faisao-select.webp" alt="Faisão Select — por Irmãos Faisão" class="h-20 w-auto sm:h-24">
        <h2 class="mt-8 font-serif text-4xl leading-tight sm:text-5xl">
          Uma seleção com<br>identidade própria.
        </h2>
        <p class="mt-5 max-w-md text-sm leading-relaxed text-white/85">
          Conheça a proposta premium: critérios de seleção por produto e uma apresentação pensada para o varejo.
        </p>
        <SiteLink class="mt-8 inline-flex bg-site-paper px-6 py-4 text-sm font-bold text-site-green" arrow>
          Conhecer a Faisão Select
        </SiteLink>
      </div>
    </section>

    <!-- Para supermercados -->
    <section id="supermercados" class="mx-auto grid max-w-7xl scroll-mt-24 gap-12 px-5 py-20 sm:px-8 lg:grid-cols-2 lg:px-10 lg:py-28">
      <div>
        <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
          Para quem abastece o varejo
        </p>
        <h2 class="mt-4 font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
          Uma proposta clara<br class="hidden sm:block"> para o seu fornecimento.
        </h2>
        <p class="mt-6 max-w-md text-sm leading-relaxed text-site-ink/65">
          Produtos, padrão, volume, embalagem e condição comercial precisam fazer sentido juntos.
        </p>
        <SiteLink to="/portal" arrow class="mt-8 text-sm font-bold text-site-green hover:text-site-red">
          Ver como funciona
        </SiteLink>
      </div>
      <ol class="divide-y divide-black/10 border-t border-black/10">
        <li v-for="s in steps" :key="s.n" class="flex gap-5 py-7">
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
        <NuxtLink to="/portal/produtos" class="group inline-flex shrink-0 items-center gap-10 self-start bg-site-paper px-6 py-4 text-sm font-bold text-site-green lg:self-auto">
          Montar solicitação
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
        </NuxtLink>
      </div>
    </section>
  </div>
</template>
