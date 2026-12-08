<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })
useHead({ title: 'Produtos e preços · Área do cliente' })

type Product = components['schemas']['PortalProduct']

// Os produtos com o preço que vale HOJE para este cliente (a tabela dele já
// aplicada). Sem preço publicado hoje: "preço a confirmar". O preço muda ao
// longo do dia: a lista se atualiza sozinha a cada 2 minutos e ao voltar
// para a aba. Produto da linha Faisão Select tem um segundo bloco, com o
// preço Select e se há caixa Select disponível.
const api = useApi()
const cart = usePortalCartStore()
type Offer = Product['prices'][number]
type Line = 'conventional' | 'select'
const cartItem = (p: Product, f: Offer, line: Line = 'conventional') => ({
  productId: p.id, productName: p.name, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null, unitLabel: f.unitLabel, price: f.price ?? null,
})
const inCart = (p: Product, f: Offer, line: Line = 'conventional') => cart.quantityOf({ productId: p.id, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null })
const search = ref('')
const debounced = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(timer)
  timer = setTimeout(() => { debounced.value = v.trim() }, 250)
})
const category = ref<string>('all')
const onlyAvailable = ref(false)
const onlySelect = ref(false)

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
  .filter(p => !onlySelect.value || !!p.select)
  .filter(p => !onlyAvailable.value || (onlySelect.value ? !!p.select?.available : p.available || !!p.select?.available)))
const hasSelect = computed(() => (data.value?.items ?? []).some(p => p.select))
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
      <div class="flex flex-wrap items-center gap-4 sm:ml-auto">
        <USwitch v-if="hasSelect" v-model="onlySelect" label="Faisão Select" color="success" data-testid="portal-only-select" />
        <USwitch v-model="onlyAvailable" label="Só disponíveis" />
      </div>
    </div>

    <div v-if="items.length" class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <div
        v-for="p in items"
        :key="p.id"
        class="rounded-xl border border-default bg-default p-4"
        :class="{ 'opacity-70': !p.available && !p.select?.available }"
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
        <!-- Faisão Select: preço e estoque próprios -->
        <div v-if="p.select" class="mt-3 rounded-lg border border-success/30 bg-success/5 p-2.5" data-testid="portal-product-select">
          <div class="flex items-center justify-between gap-2">
            <span class="text-sm font-semibold text-success">Faisão Select</span>
            <UBadge
              :label="p.select.available ? 'Disponível' : 'Esgotado'"
              :color="p.select.available ? 'success' : 'neutral'"
              variant="subtle"
              size="sm"
              data-testid="portal-select-availability"
            />
          </div>
          <ul class="mt-1.5 space-y-1">
            <li v-for="f in p.select.prices" :key="`s-${f.unitKind}-${f.packagingId}`" class="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-sm">
              <span class="text-muted">{{ f.unitKind === 'kg' ? 'Quilo' : `Por ${f.unitLabel}` }}</span>
              <span class="ml-auto flex items-center gap-2">
                <span v-if="f.price" class="text-base font-semibold text-highlighted">{{ money(f.price) }}</span>
                <span v-else class="italic text-muted">preço a confirmar</span>
                <UInputNumber
                  v-if="inCart(p, f, 'select')"
                  :model-value="inCart(p, f, 'select')"
                  :min="0"
                  :step="1"
                  :step-snapping="false"
                  size="xs"
                  class="w-28"
                  :aria-label="`Quantidade de ${p.name} Faisão Select (${f.unitLabel})`"
                  @update:model-value="(v) => cart.set(cartItem(p, f, 'select'), Number(v ?? 0))"
                />
                <UButton
                  v-else
                  icon="i-lucide-plus"
                  size="xs"
                  color="success"
                  variant="outline"
                  :aria-label="`Adicionar ${p.name} Faisão Select (${f.unitLabel}) ao pedido`"
                  data-testid="portal-add-select"
                  @click="cart.set(cartItem(p, f, 'select'), 1)"
                />
              </span>
            </li>
          </ul>
        </div>
      </div>
    </div>
    <p v-else-if="!pending" class="py-10 text-center text-sm text-muted">
      Nenhum produto encontrado.
    </p>
  </div>
</template>
