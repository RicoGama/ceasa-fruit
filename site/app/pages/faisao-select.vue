<script setup lang="ts">
// Página da linha premium Faisão Select, conforme o layout do designer.
// A lista "Frutas para cotar na linha Select" vem do catálogo enviado pelo
// box: os itens marcados com a opção Select na tela "Catálogo do site".
const { data } = await useCatalog()
// Os disponíveis hoje primeiro; a ordem do catálogo vale dentro de cada grupo.
const items = computed(() => (data.value?.items ?? []).filter(i => i.selectOption)
  .map((i, n) => ({ i, n }))
  .sort((a, b) => Number(b.i.selectStatus === 'available') - Number(a.i.selectStatus === 'available') || a.n - b.n)
  .map(x => x.i))
const quote = useQuote()

const pillars = [
  { n: '01', title: 'Seleção definida', text: 'Variedade, calibre, aparência e maturação conforme ficha e acordo comercial.' },
  { n: '02', title: 'Conservação adequada', text: 'Formato e manuseio compatíveis com o produto e com a jornada até a loja.' },
  { n: '03', title: 'Identidade no varejo', text: 'Adesivos e embalagens para reconhecer a linha, sem esconder a fruta.' },
]

const title = 'Faisão Select — Linha premium da Irmãos Faisão'
const description = 'Uma linha premium para unir critérios de qualidade e uma apresentação reconhecível no varejo. Cote os itens Faisão Select.'
useSeoMeta({
  title, description,
  ogTitle: title, ogDescription: description, ogType: 'website', ogLocale: 'pt_BR', ogImage: '/site/frutas-caixotes.webp',
})
</script>

<template>
  <div>
    <!-- Abertura -->
    <section class="grid bg-[#f7f4eb] lg:min-h-[34rem] lg:grid-cols-2">
      <div class="flex flex-col justify-center px-5 py-14 sm:px-8 lg:py-20 lg:pl-[max(2.5rem,calc((100vw-80rem)/2+2.5rem))] lg:pr-12">
        <img src="/site/faisao-select-cor.webp" alt="Faisão Select — por Irmãos Faisão" class="h-20 w-auto self-start sm:h-24" width="464" height="172">
        <h1 class="mt-10 font-serif text-4xl leading-tight text-site-ink sm:text-5xl">
          O cuidado aparece<br>
          <span class="italic">na seleção.</span>
        </h1>
        <p class="mt-6 max-w-md text-sm leading-relaxed text-site-ink/70 sm:text-base">
          Uma linha premium para unir critérios de qualidade e uma apresentação reconhecível no varejo.
        </p>
        <NuxtLink to="/faisao-select#cotacao-select" class="group mt-8 inline-flex items-center gap-10 self-start bg-site-green px-6 py-4 text-sm font-bold text-white transition hover:bg-site-ink">
          Cotar itens Faisão Select
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
        </NuxtLink>
      </div>
      <div class="relative min-h-72 sm:min-h-96 lg:min-h-0">
        <img src="/site/frutas-caixotes.webp" alt="Caixas com laranjas, peras, maçãs e uvas selecionadas" class="absolute inset-0 size-full object-cover" fetchpriority="high">
      </div>
    </section>

    <!-- Itens para cotar na linha Select (do catálogo do box) -->
    <section id="cotacao-select" class="mx-auto max-w-7xl scroll-mt-24 px-5 py-20 sm:px-8 lg:px-10 lg:py-24">
      <div class="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Cotação Select
          </p>
          <h2 class="mt-4 font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
            Frutas para cotar na linha Select
          </h2>
        </div>
        <p class="max-w-xs text-sm leading-relaxed text-site-ink/65">
          Selecione os itens e informe as quantidades na sua cotação.
        </p>
      </div>
      <ul v-if="items.length" class="mt-10 divide-y divide-black/10 border-b border-black/10">
        <CatalogRow v-for="i in items" :key="i.id" :item="i" />
      </ul>
      <p v-else class="mt-10 border-y border-black/10 py-12 text-center text-sm text-site-ink/60" data-testid="site-empty">
        Os itens da linha Select estão sendo atualizados. Fale com o comercial ou veja o
        <NuxtLink to="/produtos" class="font-semibold text-site-green underline-offset-2 hover:underline">catálogo completo</NuxtLink>.
      </p>
      <NuxtLink to="/cotacao" class="mt-8 flex items-center gap-2 bg-site-green px-6 py-4 text-sm text-white" data-testid="site-review">
        Revisar minha solicitação
        <ClientOnly><strong>{{ quote.count.value }}</strong></ClientOnly>
        {{ quote.count.value === 1 ? 'item' : 'itens' }}
        <UIcon name="i-lucide-arrow-up-right" class="size-4" />
      </NuxtLink>
    </section>

    <!-- O padrão da linha -->
    <section class="mx-auto max-w-7xl px-5 pb-20 sm:px-8 lg:px-10 lg:pb-28">
      <div class="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            O padrão da linha
          </p>
          <h2 class="mt-4 font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
            Premium começa<br>pelo produto.
          </h2>
        </div>
        <p class="max-w-xs text-sm leading-relaxed text-site-ink/65">
          A proposta de seleção deve ser definida por item e comprovada no lote, antes de chegar à embalagem.
        </p>
      </div>
      <ol class="mt-12 grid gap-10 md:grid-cols-3 md:gap-12">
        <li v-for="p in pillars" :key="p.n" class="border-t border-black/15 pt-6">
          <span class="text-xs font-medium text-site-rust">{{ p.n }}</span>
          <p class="mt-4 font-display text-lg font-bold">
            {{ p.title }}
          </p>
          <p class="mt-2 text-sm leading-relaxed text-site-ink/65">
            {{ p.text }}
          </p>
        </li>
      </ol>
    </section>

    <!-- Identidade no granel -->
    <section class="grid lg:grid-cols-2">
      <div class="relative min-h-72 sm:min-h-96">
        <img src="/site/frutas-caixotes.webp" alt="Frutas selecionadas em caixotes no depósito" class="absolute inset-0 size-full object-cover object-bottom" loading="lazy">
      </div>
      <div class="flex flex-col justify-center bg-[#f7f4eb] px-5 py-14 sm:px-8 lg:px-12 lg:py-20 lg:pr-[max(2.5rem,calc((100vw-80rem)/2+2.5rem))]">
        <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
          Identidade no granel
        </p>
        <h2 class="mt-4 font-display text-3xl font-extrabold leading-tight tracking-tight sm:text-4xl">
          Reconhecimento<br>em cada escolha.
        </h2>
        <p class="mt-5 max-w-md text-sm leading-relaxed text-site-ink/70">
          A marca acompanha o produto na apresentação, enquanto a especificação e a origem acompanham a proposta de fornecimento.
        </p>
        <NuxtLink to="/cotacao" class="group mt-8 inline-flex items-center gap-10 self-start bg-site-green px-6 py-4 text-sm font-bold text-white transition hover:bg-site-ink">
          Conversar sobre um piloto
          <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
        </NuxtLink>
      </div>
    </section>

    <!-- Seleção premium -->
    <section class="mx-auto grid max-w-7xl gap-8 px-5 py-20 sm:px-8 lg:grid-cols-2 lg:items-center lg:px-10 lg:py-28">
      <h2 class="font-serif text-3xl leading-tight sm:text-4xl">
        Seleção premium.<br>Origem e atributos claros.
      </h2>
      <p class="max-w-md text-sm leading-relaxed text-site-ink/65">
        A linha inicial considera produtos convencionais selecionados. Uma oferta orgânica depende de fornecedores, certificações e controles específicos.
      </p>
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
