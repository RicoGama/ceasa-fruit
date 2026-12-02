<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })
useHead({ title: 'Produtos e preços · Área do cliente' })

type Product = components['schemas']['PortalProduct']

// Os produtos com o preço que vale HOJE para este cliente (a tabela dele já
// aplicada). Sem preço publicado hoje: "preço a confirmar". O preço muda ao
// longo do dia: a lista se atualiza sozinha a cada 2 minutos e ao voltar
// para a aba.
const api = useApi()
const cart = usePortalCartStore()
type Offer = Product['prices'][number]
const cartItem = (p: Product, f: Offer) => ({
  productId: p.id, productName: p.name, unitKind: f.unitKind, packagingId: f.packagingId ?? null, unitLabel: f.unitLabel, price: f.price ?? null,
})
const inCart = (p: Product, f: Offer) => cart.quantityOf({ productId: p.id, unitKind: f.unitKind, packagingId: f.packagingId ?? null })
const search = ref('')
const debounced = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(timer)
  timer = setTimeout(() => { debounced.value = v.trim() }, 250)
})
const category = ref<string>('all')
const onlyAvailable = ref(false)

const { data, refresh, pending } = await useAsyncData('portal-products', async () => {
  const { data } = await api.GET('/portal/products', { params: { query: { search: debounced.value || undefined } } })
  return data ?? { date: '', items: [] as Product[] }
}, { watch: [debounced] })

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

const categories = computed(() => {
  const seen = new Set((data.value?.items ?? []).map(p => p.category))
  return [{ label: 'Todos', value: 'all' }, ...Object.entries(productCategoryLabels)
    .filter(([k]) => seen.has(k)).map(([value, label]) => ({ label, value }))]
})
const items = computed(() => (data.value?.items ?? [])
  .filter(p => category.value === 'all' || p.category === category.value)
  .filter(p => !onlyAvailable.value || p.available))
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const today = computed(() => data.value?.date ? formatDate(`${data.value.date}T12:00:00`) : '')
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-end justify-between gap-2">
      <div>
        <h1 class="text-2xl font-bold text-highlighted">
          Produtos e preços do dia
        </h1>
        <p class="text-sm text-muted">
          Preços de hoje{{ today ? `, ${today}` : '' }}, já com as condições do seu cadastro.
        </p>
      </div>
      <UButton icon="i-lucide-refresh-cw" color="neutral" variant="ghost" size="sm" :loading="pending" aria-label="Atualizar" @click="refresh()" />
    </div>

    <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
      <UInput v-model="search" icon="i-lucide-search" placeholder="Buscar produto" class="w-full sm:max-w-xs" data-testid="portal-product-search" />
      <UTabs v-model="category" :items="categories" :content="false" size="sm" class="w-full overflow-x-auto sm:w-fit" />
      <USwitch v-model="onlyAvailable" label="Só disponíveis" class="sm:ml-auto" />
    </div>

    <div v-if="items.length" class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <div
        v-for="p in items"
        :key="p.id"
        class="rounded-xl border border-default bg-default p-4"
        :class="{ 'opacity-70': !p.available }"
        data-testid="portal-product"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <p class="font-medium text-highlighted">
              {{ p.name }}
            </p>
            <p class="text-xs text-muted">
              {{ productCategoryLabels[p.category as keyof typeof productCategoryLabels] ?? p.category }}
            </p>
          </div>
          <UBadge
            :label="p.available ? 'Disponível' : 'Esgotado'"
            :color="p.available ? 'success' : 'neutral'"
            variant="subtle"
            size="sm"
            data-testid="portal-product-availability"
          />
        </div>
        <ul class="mt-3 space-y-1">
          <li v-for="f in p.prices" :key="`${f.unitKind}-${f.packagingId}`" class="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-sm" data-testid="portal-product-price">
            <span class="text-muted">{{ f.unitKind === 'kg' ? 'Quilo' : `Por ${f.unitLabel}` }}</span>
            <span class="ml-auto flex items-center gap-2">
              <span v-if="f.price" class="text-base font-semibold text-highlighted">{{ money(f.price) }}</span>
              <span v-else class="italic text-muted">preço a confirmar</span>
              <UInputNumber
                v-if="inCart(p, f)"
                :model-value="inCart(p, f)"
                :min="0"
                :step="1"
                :step-snapping="false"
                size="xs"
                class="w-28"
                :aria-label="`Quantidade de ${p.name} (${f.unitLabel})`"
                data-testid="portal-cart-qty"
                @update:model-value="(v) => cart.set(cartItem(p, f), Number(v ?? 0))"
              />
              <UButton
                v-else
                icon="i-lucide-plus"
                size="xs"
                color="neutral"
                variant="outline"
                :aria-label="`Adicionar ${p.name} (${f.unitLabel}) ao pedido`"
                data-testid="portal-add-to-cart"
                @click="cart.set(cartItem(p, f), 1)"
              />
            </span>
          </li>
        </ul>
      </div>
    </div>
    <p v-else-if="!pending" class="py-10 text-center text-sm text-muted">
      Nenhum produto encontrado.
    </p>
  </div>
</template>
