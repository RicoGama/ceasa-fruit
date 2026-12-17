<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })
useHead({ title: 'Catálogo · Área do cliente' })

type Product = components['schemas']['PortalProduct']
type Offer = Product['prices'][number]
type Line = 'conventional' | 'select'

// Catálogo da área do cliente: os produtos em cartões, com o preço que vale
// HOJE para este cliente (a tabela dele aplicada) ou "preço a confirmar". O
// cliente adiciona ao mix e manda a cotação ao comercial. Faisão Select tem
// o botão próprio. Ao lado (tela larga), a cotação sendo montada; no
// celular, a barra embaixo. Cliente com várias lojas escolhe a loja.
const api = useApi()
const portal = usePortalStore()
const cart = usePortalCartStore()
const customerName = computed(() => portal.me?.customer.tradeName || portal.me?.customer.name || '')
const stores = computed(() => portal.me?.stores ?? [])
const storeModel = computed({
  get: () => cart.store?.id,
  set: (v: number | undefined) => { cart.storeId = v ?? null },
})

const cartItem = (p: Product, f: Offer, line: Line = 'conventional') => ({
  productId: p.id, productName: p.name, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null, unitLabel: f.unitLabel, price: f.price ?? null,
})
const qtyOf = (p: Product, f: Offer, line: Line = 'conventional') => cart.quantityOf({ productId: p.id, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null })

const search = ref('')
const debounced = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(timer)
  timer = setTimeout(() => { debounced.value = v.trim() }, 250)
})
const category = ref<string>('all')

const { data, refresh } = await useAsyncData('portal-products', async () => {
  const { data } = await api.GET('/portal/products', { params: { query: { search: debounced.value || undefined } } })
  return data ?? { date: '', items: [] as Product[] }
}, { watch: [debounced] })

// O preço muda ao longo do dia: atualiza a cada 2 minutos e ao voltar para a aba.
let poll: ReturnType<typeof setInterval> | undefined
function onVisible() { if (document.visibilityState === 'visible') refresh() }
onMounted(() => {
  poll = setInterval(() => { if (document.visibilityState === 'visible') refresh() }, 120_000)
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => {
  clearInterval(poll)
  clearTimeout(timer)
  document.removeEventListener('visibilitychange', onVisible)
})

const plural: Record<string, string> = { fruit: 'Frutas', vegetable: 'Legumes', leafy: 'Verduras', egg: 'Ovos', other: 'Outros' }
const categories = computed(() => {
  const seen = new Set((data.value?.items ?? []).map(p => p.category))
  return [{ label: 'Todos', value: 'all' }, ...Object.keys(plural).filter(k => seen.has(k)).map(k => ({ label: plural[k]!, value: k }))]
})
const items = computed(() => (data.value?.items ?? []).filter(p => category.value === 'all' || p.category === category.value))

// O ícone e a cor do quadradinho de cada produto, pelo tipo.
const looks: Record<string, { icon: string, tone: string }> = {
  fruit: { icon: 'i-lucide-apple', tone: 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300' },
  vegetable: { icon: 'i-lucide-carrot', tone: 'bg-orange-50 text-orange-700 dark:bg-orange-500/15 dark:text-orange-300' },
  leafy: { icon: 'i-lucide-leaf', tone: 'bg-lime-50 text-lime-700 dark:bg-lime-500/15 dark:text-lime-300' },
  egg: { icon: 'i-lucide-egg', tone: 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300' },
  other: { icon: 'i-lucide-package', tone: 'bg-elevated text-muted' },
}
const look = (c: string) => looks[c] ?? looks.other!
const catLabel = (c: string) => productCategoryLabels[c as keyof typeof productCategoryLabels] ?? c
const money = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const unitText = (f: Offer) => f.unitKind === 'kg' ? 'kg' : f.unitLabel

// Adicionar: a primeira forma de comprar (com mais de uma, escolhe na lista).
const addMenu = (p: Product, line: Line) => (line === 'select' ? p.select?.prices ?? [] : p.prices).map(f => ({
  label: `Por ${unitText(f)}${f.price ? ` · ${money(f.price)}` : ''}`,
  onSelect: () => cart.set(cartItem(p, f, line), 1),
}))
const inCartLines = (p: Product) => [
  ...p.prices.filter(f => qtyOf(p, f)).map(f => ({ f, line: 'conventional' as Line })),
  ...(p.select?.prices ?? []).filter(f => qtyOf(p, f, 'select')).map(f => ({ f, line: 'select' as Line })),
]
const today = computed(() => data.value?.date ? formatDate(`${data.value.date}T12:00:00`) : '')
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <p class="text-[11px] font-bold uppercase tracking-[0.14em] text-muted">
          Área do cliente · {{ customerName }}
        </p>
        <h1 class="mt-2 font-display text-4xl font-bold tracking-tight text-highlighted">
          Catálogo
        </h1>
        <p class="mt-1 text-sm text-muted">
          Escolha os produtos e encaminhe seu mix ao comercial da {{ portal.me?.company }}.<template v-if="today">
            Preços de {{ today }}.
          </template>
        </p>
      </div>
      <UFormField v-if="stores.length" label="Loja compradora" :ui="{ label: 'text-xs font-semibold' }">
        <USelect v-model="storeModel" :items="stores.map(s => ({ label: s.name, value: s.id }))" class="w-48" data-testid="portal-store" />
      </UFormField>
    </div>

    <div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_22rem]">
      <!-- Produtos -->
      <div class="space-y-4">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
          <UTabs v-model="category" :items="categories" :content="false" size="sm" class="w-full overflow-x-auto sm:w-fit" data-testid="portal-categories" />
          <UInput v-model="search" icon="i-lucide-search" placeholder="Buscar produto" class="w-full sm:ml-auto sm:max-w-xs" data-testid="portal-product-search" />
        </div>

        <div v-if="items.length" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          <article
            v-for="p in items"
            :key="p.id"
            class="flex flex-col rounded-2xl border border-default bg-default p-4 shadow-xs"
            :class="{ 'opacity-70': !p.available && !p.select?.available }"
            data-testid="portal-product"
          >
            <div class="flex items-start justify-between gap-2">
              <span class="flex size-10 items-center justify-center rounded-xl" :class="look(p.category).tone">
                <UIcon :name="look(p.category).icon" class="size-5" />
              </span>
              <UBadge v-if="!p.available && !p.select?.available" label="Esgotado" color="neutral" variant="subtle" size="sm" data-testid="portal-product-availability" />
            </div>
            <p class="mt-3 text-xs text-muted">
              {{ catLabel(p.category) }}
            </p>
            <h2 class="text-lg font-bold text-highlighted">
              {{ p.name }}
            </h2>
            <p class="mt-0.5 text-sm" data-testid="portal-product-price">
              <template v-if="p.prices[0]?.price">
                <span class="font-semibold text-highlighted">{{ money(p.prices[0].price) }}</span>
                <span class="text-muted"> / {{ unitText(p.prices[0]) }}</span>
                <span v-if="p.prices.length > 1" class="text-muted"> · {{ p.prices.length }} formas</span>
              </template>
              <span v-else class="italic text-muted">preço a confirmar</span>
            </p>

            <!-- No mix: a quantidade de cada forma -->
            <ul v-if="inCartLines(p).length" class="mt-3 space-y-1.5">
              <li v-for="x in inCartLines(p)" :key="`${x.line}-${x.f.unitKind}-${x.f.packagingId}`" class="flex items-center justify-between gap-2 text-sm">
                <span class="min-w-0 truncate text-muted">
                  <span v-if="x.line === 'select'" class="font-semibold text-success">Select · </span>por {{ unitText(x.f) }}
                </span>
                <UInputNumber
                  :model-value="qtyOf(p, x.f, x.line)"
                  :min="0"
                  :step="1"
                  :step-snapping="false"
                  size="xs"
                  class="w-28"
                  :aria-label="`Quantidade de ${p.name} (${unitText(x.f)})`"
                  data-testid="portal-cart-qty"
                  @update:model-value="(v) => cart.set(cartItem(p, x.f, x.line), Number(v ?? 0))"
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
                data-testid="portal-add-to-cart"
                @click="cart.set(cartItem(p, p.prices[0]!), 1)"
              />
              <UDropdownMenu v-else-if="p.prices.length" :items="addMenu(p, 'conventional')">
                <UButton label="Adicionar" icon="i-lucide-plus" trailing-icon="i-lucide-chevron-down" size="sm" color="neutral" variant="outline" data-testid="portal-add-to-cart" />
              </UDropdownMenu>
              <template v-if="p.select?.prices.length">
                <UButton
                  v-if="p.select.prices.length === 1"
                  label="Cotar Select"
                  size="sm"
                  color="success"
                  variant="soft"
                  :disabled="!!qtyOf(p, p.select.prices[0]!, 'select')"
                  data-testid="portal-add-select"
                  @click="cart.set(cartItem(p, p.select.prices[0]!, 'select'), 1)"
                />
                <UDropdownMenu v-else :items="addMenu(p, 'select')">
                  <UButton label="Cotar Select" trailing-icon="i-lucide-chevron-down" size="sm" color="success" variant="soft" data-testid="portal-add-select" />
                </UDropdownMenu>
              </template>
            </div>
          </article>
        </div>
        <p v-else class="py-10 text-center text-sm text-muted">
          Nenhum produto encontrado.
        </p>
      </div>

      <!-- Minha cotação (tela larga) -->
      <aside class="hidden lg:block">
        <div class="sticky top-4 rounded-2xl border border-default bg-default p-4 shadow-xs" data-testid="portal-quote-panel">
          <div class="flex items-start justify-between gap-2">
            <div>
              <p class="font-display text-xl font-bold text-highlighted">
                Minha cotação
              </p>
              <p class="text-xs text-muted">
                {{ cart.count === 1 ? '1 item selecionado' : `${cart.count} itens selecionados` }}<template v-if="cart.store">
                  · Loja {{ cart.store.name }}
                </template>
              </p>
            </div>
            <UIcon name="i-lucide-shopping-basket" class="size-5 text-primary" />
          </div>
          <div v-if="!cart.count" class="mt-4 flex flex-col items-center gap-2 rounded-xl bg-elevated/60 px-4 py-8 text-center text-sm text-muted">
            <UIcon name="i-lucide-package" class="size-6 text-dimmed" />
            Adicione produtos ao seu mix para montar a cotação.
          </div>
          <template v-else>
            <ul class="mt-4 max-h-[50vh] divide-y divide-default overflow-y-auto">
              <li v-for="i in cart.items" :key="`${i.line ?? 'conventional'}/${i.productId}/${i.unitKind}/${i.packagingId}`" class="flex items-center gap-2 py-2">
                <div class="min-w-0 flex-1">
                  <p class="truncate text-sm font-medium text-highlighted">
                    {{ i.productName }}<span v-if="i.line === 'select'" class="text-success"> Select</span>
                  </p>
                  <p class="text-xs text-muted">
                    {{ i.quantity.toLocaleString('pt-BR') }} × {{ i.unitKind === 'kg' ? 'kg' : i.unitLabel }}<template v-if="i.price">
                      · {{ money(Number(i.price) * i.quantity) }}
                    </template>
                  </p>
                </div>
                <UButton icon="i-lucide-x" color="neutral" variant="ghost" size="xs" :aria-label="`Tirar ${i.productName}`" @click="cart.set(i, 0)" />
              </li>
            </ul>
            <p class="mt-3 flex justify-between text-sm">
              <span class="text-muted">Estimado</span>
              <span class="font-semibold text-highlighted">{{ money(cart.estimated) }}</span>
            </p>
            <p v-if="cart.unpriced" class="text-right text-xs text-muted">
              + {{ cart.unpriced === 1 ? '1 item' : `${cart.unpriced} itens` }} a confirmar
            </p>
            <UButton label="Revisar e enviar" icon="i-lucide-send" block class="mt-4" to="/portal/pedido" data-testid="portal-quote-send" />
          </template>
        </div>
      </aside>
    </div>
  </div>
</template>
