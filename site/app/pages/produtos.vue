<script setup lang="ts">
// Catálogo B2B, conforme o layout do designer. A lista vem do sistema do
// box (Catálogo do site), que a envia para cá quando muda.
interface Item {
  id: number
  name: string
  category: 'fruit' | 'exotic' | 'egg'
  description: string | null
  selectOption: boolean
  line: 'faisaozinho' | 'select' | null
}

const tabs = [
  { slug: 'todos', label: 'Todos', title: 'Produtos', category: null },
  { slug: 'frutas', label: 'Frutas', title: 'Frutas', category: 'fruit' },
  { slug: 'exoticas', label: 'Frutas exóticas', title: 'Frutas exóticas', category: 'exotic' },
  { slug: 'ovos', label: 'Ovos', title: 'Ovos', category: 'egg' },
] as const
const categoryLabel = { fruit: 'Frutas', exotic: 'Frutas exóticas', egg: 'Ovos' } as const

const route = useRoute()
const router = useRouter()
const tab = computed(() => tabs.find(t => t.slug === route.query.categoria) ?? tabs[0])
function setTab(slug: string) {
  router.replace({ query: { ...route.query, categoria: slug === 'todos' ? undefined : slug } })
}
const search = ref('')
const onlySelect = ref(false)

const { data } = await useFetch<{ items: Item[], updatedAt: string | null }>('/api/catalog', { key: 'catalog' })
const norm = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
const items = computed(() => (data.value?.items ?? [])
  .filter(i => !tab.value.category || i.category === tab.value.category)
  .filter(i => !onlySelect.value || i.selectOption)
  .filter(i => !search.value.trim() || norm(i.name).includes(norm(search.value.trim()))))

const quote = useQuote()

useSeoMeta({
  title: () => `${tab.value.title} — Catálogo Irmãos Faisão`,
  description: 'Catálogo de frutas, frutas exóticas e ovos da Irmãos Faisão. Selecione os itens e prepare uma solicitação de cotação.',
})
</script>

<template>
  <div>
    <section class="bg-site-paper">
      <div class="mx-auto flex max-w-7xl flex-col gap-6 px-5 py-14 sm:px-8 lg:flex-row lg:items-center lg:justify-between lg:px-10 lg:py-20">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Catálogo B2B
          </p>
          <h1 class="mt-4 font-display text-5xl font-extrabold tracking-tight sm:text-6xl">
            {{ tab.title }}
          </h1>
        </div>
        <p class="max-w-md text-base leading-relaxed text-site-ink/65">
          Selecione os itens para preparar uma solicitação. Confirme preço, disponibilidade e especificações na cotação comercial.
        </p>
      </div>
    </section>

    <section class="mx-auto max-w-7xl px-5 py-12 sm:px-8 lg:px-10">
      <div class="flex flex-col gap-5 lg:flex-row lg:items-end lg:justify-between">
        <nav class="-mx-1 flex gap-1 overflow-x-auto" aria-label="Categorias">
          <button
            v-for="t in tabs"
            :key="t.slug"
            type="button"
            class="shrink-0 border-b-2 px-2 py-2 text-sm font-medium transition"
            :class="tab.slug === t.slug ? 'border-site-red text-site-red' : 'border-transparent text-site-ink/80 hover:text-site-red'"
            :data-testid="`site-tab-${t.slug}`"
            @click="setTab(t.slug)"
          >
            {{ t.label }}
          </button>
        </nav>
        <div class="flex flex-col gap-4 sm:flex-row sm:items-end">
          <label class="block text-xs font-medium text-site-ink/70">
            Buscar produto
            <input v-model="search" type="search" placeholder="Digite o nome" class="mt-1.5 block w-full border border-black/15 bg-white px-3 py-2.5 text-sm text-site-ink outline-none focus:border-site-green sm:w-64" data-testid="site-search">
          </label>
          <label class="flex items-center gap-2 pb-2.5 text-xs text-site-ink/80">
            <input v-model="onlySelect" type="checkbox" class="size-4 accent-site-green" data-testid="site-only-select">
            Somente itens com opção Faisão Select
          </label>
        </div>
      </div>
      <p class="mt-5 text-xs text-site-ink/55">
        Itens para consulta. O comercial confirma disponibilidade, formato e volumes na cotação.
      </p>

      <ul v-if="items.length" class="mt-6 divide-y divide-black/10 border-y border-black/10">
        <li v-for="i in items" :key="i.id" class="flex flex-col gap-4 py-7 sm:flex-row sm:items-center sm:justify-between" data-testid="site-item">
          <div class="min-w-0">
            <p class="text-[0.65rem] text-site-rust">
              {{ categoryLabel[i.category] }}<template v-if="i.selectOption">
                / Disponível para consulta Select
              </template>
            </p>
            <h2 class="mt-1 font-display text-xl font-extrabold tracking-tight sm:text-2xl">
              {{ i.name }}
            </h2>
            <p v-if="i.description" class="mt-1 text-sm text-site-ink/65">
              {{ i.description }}
            </p>
          </div>
          <div class="flex shrink-0 flex-wrap items-center gap-3">
            <SiteLink v-if="i.line === 'faisaozinho'" to="/#faisaozinho" class="text-xs font-medium text-site-ink/80 hover:text-site-red">
              Conhecer a linha
            </SiteLink>
            <SiteLink v-else-if="i.selectOption" class="text-xs font-medium text-site-ink/80">
              Ver ficha
            </SiteLink>
            <button
              type="button"
              class="inline-flex items-center gap-2 border px-4 py-3 text-xs font-medium transition"
              :class="quote.has(i.id) ? 'border-site-green bg-site-green/5 text-site-green' : 'border-black/15 bg-white text-site-ink hover:border-site-green'"
              data-testid="site-add"
              @click="quote.toggle({ id: i.id, name: i.name, select: false })"
            >
              <ClientOnly>
                {{ quote.has(i.id) ? 'Na cotação' : 'Adicionar à cotação' }}
                <UIcon :name="quote.has(i.id) ? 'i-lucide-check' : 'i-lucide-plus'" class="size-3.5" />
                <template #fallback>
                  Adicionar à cotação <UIcon name="i-lucide-plus" class="size-3.5" />
                </template>
              </ClientOnly>
            </button>
            <button
              v-if="i.selectOption"
              type="button"
              class="inline-flex items-center gap-2 bg-site-green px-4 py-3 text-xs font-medium text-white transition hover:bg-site-ink"
              data-testid="site-add-select"
              @click="quote.toggle({ id: i.id, name: i.name, select: true })"
            >
              <ClientOnly>
                {{ quote.has(i.id, true) ? 'Select na cotação' : 'Cotar Faisão Select' }}
                <UIcon :name="quote.has(i.id, true) ? 'i-lucide-check' : 'i-lucide-plus'" class="size-3.5" />
                <template #fallback>
                  Cotar Faisão Select <UIcon name="i-lucide-plus" class="size-3.5" />
                </template>
              </ClientOnly>
            </button>
          </div>
        </li>
      </ul>
      <p v-else class="mt-10 border-y border-black/10 py-12 text-center text-sm text-site-ink/60" data-testid="site-empty">
        {{ data?.items.length ? 'Nenhum item encontrado com esses filtros.' : 'O catálogo está sendo atualizado. Volte em instantes ou fale com o comercial.' }}
      </p>

      <NuxtLink to="/cotacao" class="sticky bottom-4 mt-8 flex items-center gap-2 bg-site-green px-6 py-4 text-sm text-white shadow-lg" data-testid="site-review">
        Revisar minha solicitação
        <ClientOnly><strong>{{ quote.count.value }}</strong></ClientOnly>
        {{ quote.count.value === 1 ? 'item' : 'itens' }}
        <UIcon name="i-lucide-arrow-up-right" class="size-4" />
      </NuxtLink>
    </section>
  </div>
</template>
