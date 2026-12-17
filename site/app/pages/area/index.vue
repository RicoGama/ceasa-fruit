<script setup lang="ts">
import type { AreaOffer, AreaProduct } from '~/composables/useArea'

// Catálogo da área do cliente: os produtos com o preço do dia DESTE cliente
// (a tabela dele, já aplicada pelo sistema). Adiciona ao mix e manda a
// cotação ao comercial. Faisão Select tem o botão próprio. Ao lado (tela
// larga), a cotação sendo montada; no celular, a barra embaixo.
definePageMeta({ layout: 'area', middleware: 'area' })
useHead({ title: 'Catálogo · Área do cliente · Irmãos Faisão' })

type Line = 'conventional' | 'select'
const area = useArea()
const customerName = computed(() => area.me.value?.customer.tradeName || area.me.value?.customer.name || '')
const stores = computed(() => area.me.value?.stores ?? [])
const storeModel = computed({ get: () => area.store.value?.id, set: (v: number | undefined) => area.setStore(v ?? null) })

const { data, refresh } = await useFetch<{ date: string, updatedAt: string | null, items: AreaProduct[] }>('/api/area/products', { server: false })
// O preço muda ao longo do dia: atualiza a cada 2 minutos e ao voltar para a aba.
let poll: ReturnType<typeof setInterval> | undefined
function onVisible() { if (document.visibilityState === 'visible') refresh() }
onMounted(() => {
  poll = setInterval(() => { if (document.visibilityState === 'visible') refresh() }, 120_000)
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => {
  clearInterval(poll)
  document.removeEventListener('visibilitychange', onVisible)
})

const search = ref('')
const category = ref('all')
const norm = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
const categories = computed(() => {
  const seen = new Set((data.value?.items ?? []).map(p => p.category))
  return [{ label: 'Todos', value: 'all' }, ...Object.keys(areaCategoryPlural).filter(k => seen.has(k)).map(k => ({ label: areaCategoryPlural[k]!, value: k }))]
})
const items = computed(() => (data.value?.items ?? [])
  .filter(p => category.value === 'all' || p.category === category.value)
  .filter(p => !search.value.trim() || norm(p.name).includes(norm(search.value.trim()))))

const looks: Record<string, { icon: string, tone: string }> = {
  fruit: { icon: 'i-lucide-apple', tone: 'bg-rose-50 text-rose-700' },
  vegetable: { icon: 'i-lucide-carrot', tone: 'bg-orange-50 text-orange-700' },
  leafy: { icon: 'i-lucide-leaf', tone: 'bg-lime-50 text-lime-700' },
  egg: { icon: 'i-lucide-egg', tone: 'bg-amber-50 text-amber-700' },
  other: { icon: 'i-lucide-package', tone: 'bg-stone-100 text-stone-600' },
}
const look = (c: string) => looks[c] ?? looks.other!

const cartItem = (p: AreaProduct, f: AreaOffer, line: Line = 'conventional') => ({
  productId: p.id, productName: p.name, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null, unitLabel: f.unitLabel, price: f.price ?? null,
})
const qtyOf = (p: AreaProduct, f: AreaOffer, line: Line = 'conventional') => area.quantityOf({ productId: p.id, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null })
const addMenu = (p: AreaProduct, line: Line) => (line === 'select' ? p.select?.prices ?? [] : p.prices).map(f => [{
  label: `Por ${unitText(f)}${f.price ? ` · ${money(f.price)}` : ''}`,
  onSelect: () => area.set(cartItem(p, f, line), 1),
}]).flat()
const inCartLines = (p: AreaProduct) => [
  ...p.prices.filter(f => qtyOf(p, f)).map(f => ({ f, line: 'conventional' as Line })),
  ...(p.select?.prices ?? []).filter(f => qtyOf(p, f, 'select')).map(f => ({ f, line: 'select' as Line })),
]
const today = computed(() => data.value?.date ? dateBR(data.value.date) : '')
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <p class="text-[11px] font-bold uppercase tracking-[0.14em] text-site-rust">
          Área do cliente · {{ customerName }}
        </p>
        <h1 class="mt-2 font-display text-4xl font-bold tracking-tight">
          Catálogo
        </h1>
        <p class="mt-1 text-sm text-site-ink/70">
          Escolha os produtos e encaminhe seu mix ao comercial da {{ area.me.value?.company }}.<template v-if="today">
            Preços de {{ today }}, já com as condições do seu cadastro.
          </template>
        </p>
      </div>
      <UFormField v-if="stores.length" label="Loja compradora" :ui="{ label: 'text-xs font-semibold' }">
        <USelect v-model="storeModel" :items="stores.map(s => ({ label: s.name, value: s.id }))" class="w-48" data-testid="area-store" />
      </UFormField>
    </div>

    <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_22rem]">
      <div class="space-y-4">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
          <UTabs v-model="category" :items="categories" :content="false" size="sm" class="w-full overflow-x-auto sm:w-fit" />
          <UInput v-model="search" icon="i-lucide-search" placeholder="Buscar produto" class="w-full sm:ml-auto sm:max-w-xs" data-testid="area-search" />
        </div>

        <div v-if="items.length" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          <article
            v-for="p in items"
            :key="p.id"
            class="flex flex-col rounded-2xl border border-black/5 bg-white p-4 shadow-xs"
            :class="{ 'opacity-70': !p.available && !p.select?.available }"
            data-testid="area-product"
          >
            <div class="flex items-start justify-between gap-2">
              <span class="flex size-10 items-center justify-center rounded-xl" :class="look(p.category).tone">
                <UIcon :name="look(p.category).icon" class="size-5" />
              </span>
              <UBadge v-if="!p.available && !p.select?.available" label="Esgotado" color="neutral" variant="subtle" size="sm" />
            </div>
            <p class="mt-3 text-xs text-site-ink/60">
              {{ areaCategory[p.category] ?? p.category }}
            </p>
            <h2 class="text-lg font-bold">
              {{ p.name }}
            </h2>
            <p class="mt-0.5 text-sm" data-testid="area-price">
              <template v-if="p.prices[0]?.price">
                <span class="font-semibold">{{ money(p.prices[0].price) }}</span>
                <span class="text-site-ink/60"> / {{ unitText(p.prices[0]) }}</span>
                <span v-if="p.prices.length > 1" class="text-site-ink/60"> · {{ p.prices.length }} formas</span>
              </template>
              <span v-else class="italic text-site-ink/60">preço a confirmar</span>
            </p>

            <ul v-if="inCartLines(p).length" class="mt-3 space-y-1.5">
              <li v-for="x in inCartLines(p)" :key="`${x.line}-${x.f.unitKind}-${x.f.packagingId}`" class="flex items-center justify-between gap-2 text-sm">
                <span class="min-w-0 truncate text-site-ink/60">
                  <span v-if="x.line === 'select'" class="font-semibold text-site-green">Select · </span>por {{ unitText(x.f) }}
                </span>
                <UInputNumber
                  :model-value="qtyOf(p, x.f, x.line)"
                  :min="0"
                  :step="1"
                  :step-snapping="false"
                  size="xs"
                  class="w-28"
                  :aria-label="`Quantidade de ${p.name} (${unitText(x.f)})`"
                  data-testid="area-qty"
                  @update:model-value="(v) => area.set(cartItem(p, x.f, x.line), Number(v ?? 0))"
                />
              </li>
            </ul>

            <div class="mt-auto flex flex-wrap gap-2 pt-4">
              <UButton
                v-if="p.prices.length === 1"
                label="Adicionar"
                icon="i-lucide-plus"
                size="sm"
                color="neutral"
                variant="outline"
                :disabled="!!qtyOf(p, p.prices[0]!)"
                data-testid="area-add"
                @click="area.set(cartItem(p, p.prices[0]!), 1)"
              />
              <UDropdownMenu v-else-if="p.prices.length" :items="addMenu(p, 'conventional')">
                <UButton label="Adicionar" icon="i-lucide-plus" trailing-icon="i-lucide-chevron-down" size="sm" color="neutral" variant="outline" data-testid="area-add" />
              </UDropdownMenu>
              <template v-if="p.select?.prices.length">
                <UButton
                  v-if="p.select.prices.length === 1"
                  label="Cotar Select"
                  size="sm"
                  color="neutral"
                  variant="soft"
                  class="bg-site-green/10 text-site-green"
                  :disabled="!!qtyOf(p, p.select.prices[0]!, 'select')"
                  data-testid="area-add-select"
                  @click="area.set(cartItem(p, p.select.prices[0]!, 'select'), 1)"
                />
                <UDropdownMenu v-else :items="addMenu(p, 'select')">
                  <UButton label="Cotar Select" trailing-icon="i-lucide-chevron-down" size="sm" color="neutral" variant="soft" class="bg-site-green/10 text-site-green" data-testid="area-add-select" />
                </UDropdownMenu>
              </template>
            </div>
          </article>
        </div>
        <p v-else-if="data" class="py-10 text-center text-sm text-site-ink/60">
          {{ data.items.length ? 'Nenhum produto encontrado.' : 'O catálogo ainda não chegou do sistema. Tente em instantes.' }}
        </p>
      </div>

      <aside class="hidden lg:block">
        <div class="sticky top-20 rounded-2xl border border-black/5 bg-white p-4 shadow-xs" data-testid="area-quote-panel">
          <div class="flex items-start justify-between gap-2">
            <div>
              <p class="font-display text-xl font-bold">
                Minha cotação
              </p>
              <p class="text-xs text-site-ink/60">
                {{ area.count.value === 1 ? '1 item selecionado' : `${area.count.value} itens selecionados` }}<template v-if="area.store.value">
                  · Loja {{ area.store.value.name }}
                </template>
              </p>
            </div>
            <UIcon name="i-lucide-shopping-basket" class="size-5 text-site-green" />
          </div>
          <div v-if="!area.count.value" class="mt-4 flex flex-col items-center gap-2 rounded-xl bg-site-foot px-4 py-8 text-center text-sm text-site-ink/60">
            <UIcon name="i-lucide-package" class="size-6 text-site-ink/30" />
            Adicione produtos ao seu mix para montar a cotação.
          </div>
          <template v-else>
            <ul class="mt-4 max-h-[50vh] divide-y divide-black/5 overflow-y-auto">
              <li v-for="i in area.items.value" :key="`${i.line}/${i.productId}/${i.unitKind}/${i.packagingId}`" class="flex items-center gap-2 py-2">
                <div class="min-w-0 flex-1">
                  <p class="truncate text-sm font-medium">
                    {{ i.productName }}<span v-if="i.line === 'select'" class="text-site-green"> Select</span>
                  </p>
                  <p class="text-xs text-site-ink/60">
                    {{ i.quantity.toLocaleString('pt-BR') }} × {{ unitText(i) }}<template v-if="i.price">
                      · {{ money(Number(i.price) * i.quantity) }}
                    </template>
                  </p>
                </div>
                <UButton icon="i-lucide-x" color="neutral" variant="ghost" size="xs" :aria-label="`Tirar ${i.productName}`" @click="area.set(i, 0)" />
              </li>
            </ul>
            <p class="mt-3 flex justify-between text-sm">
              <span class="text-site-ink/60">Estimado</span>
              <span class="font-semibold">{{ money(area.estimated.value) }}</span>
            </p>
            <p v-if="area.unpriced.value" class="text-right text-xs text-site-ink/60">
              + {{ area.unpriced.value === 1 ? '1 item' : `${area.unpriced.value} itens` }} a confirmar
            </p>
            <UButton label="Revisar e enviar" icon="i-lucide-send" block class="mt-4 bg-site-red text-white hover:bg-site-red/90" to="/area/cotacao" data-testid="area-review" />
          </template>
        </div>
      </aside>
    </div>
  </div>
</template>
