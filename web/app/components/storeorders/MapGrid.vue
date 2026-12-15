<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'

// A grade do mapa: produtos nas linhas, lojas nas colunas, como a planilha
// do cliente. Quantidades e preço na unidade do cliente (kg, unidade); o fator
// converte para a nossa unidade de estoque (caixa de 20 kg = 20).
export interface GridStore {
  storeId: number | null // null = loja nova (é criada ao gravar)
  code: string
  name: string
  saleId?: number | null
  saleNumber?: number | null
}
export interface GridLine {
  key: number
  product: PickedProduct | null
  known: boolean // o código do cliente já estava ligado a este produto
  stockUnit: string | null
  customerCode: string
  customerDescription: string
  factor: number
  unitPrice: number | null
  quantities: (number | null)[]
  available?: number | null // disponível no box (unidade de estoque)
}

const stores = defineModel<GridStore[]>('stores', { required: true })
const lines = defineModel<GridLine[]>('lines', { required: true })
const props = defineProps<{ editable: boolean }>()

let nextKey = 1000
const cents = (n: number | null | undefined) => Math.round((n ?? 0) * 100)
const brl = (c: number) => (c / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const num = (n: number, max = 3) => n.toLocaleString('pt-BR', { maximumFractionDigits: max })

const lineQty = (l: GridLine) => l.quantities.reduce<number>((a, q) => a + (q ?? 0), 0)
const lineValue = (l: GridLine) => l.quantities.reduce<number>((a, q) => a + Math.round((q ?? 0) * cents(l.unitPrice)), 0)
const lineStock = (l: GridLine) => l.factor > 0 ? lineQty(l) / l.factor : 0
const notMultiple = (l: GridLine, q: number | null) => !!q && l.factor > 0 && Math.abs(q / l.factor - Math.round(q / l.factor)) > 1e-9
const storeValue = (i: number) => lines.value.reduce((a, l) => a + Math.round((l.quantities[i] ?? 0) * cents(l.unitPrice)), 0)
const total = computed(() => lines.value.reduce((a, l) => a + lineValue(l), 0))
const short = (l: GridLine) => l.available != null && lineStock(l) > l.available + 1e-9
const unitShort = (u: string | null) => u ? ((stockUnitShort as Record<string, string>)[u] ?? u) : ''

function setQty(l: GridLine, i: number, ev: Event) {
  const v = (ev.target as HTMLInputElement).value.replace(',', '.')
  const n = v === '' ? null : Number(v)
  l.quantities[i] = n != null && Number.isFinite(n) && n >= 0 ? n : null
}
function setNumber(l: GridLine, field: 'factor' | 'unitPrice', ev: Event) {
  const n = Number((ev.target as HTMLInputElement).value.replace(',', '.'))
  if (Number.isFinite(n) && n >= 0) (l[field] as number) = n
}
function pick(l: GridLine, p: PickedProduct | null) {
  l.product = p
  l.known = false
  l.stockUnit = null // outro produto: confira o fator
}
function addLine() {
  lines.value.push({ key: nextKey++, product: null, known: false, stockUnit: null, customerCode: '', customerDescription: '', factor: 1, unitPrice: null, quantities: stores.value.map(() => null) })
}
function removeLine(i: number) {
  lines.value.splice(i, 1)
}
const newStore = reactive({ open: false, code: '', name: '' })
function addStore() {
  if (!newStore.code.trim() && !newStore.name.trim()) return
  stores.value.push({ storeId: null, code: newStore.code.trim() || newStore.name.trim(), name: newStore.name.trim() || newStore.code.trim() })
  for (const l of lines.value) l.quantities.push(null)
  Object.assign(newStore, { open: false, code: '', name: '' })
}
function removeStore(i: number) {
  stores.value.splice(i, 1)
  for (const l of lines.value) l.quantities.splice(i, 1)
}
defineExpose({ total })
</script>

<template>
  <div class="space-y-3">
    <div class="max-h-[70vh] overflow-auto rounded-xl border border-default" data-testid="map-grid">
      <table class="min-w-full border-separate border-spacing-0 text-sm">
        <thead class="sticky top-0 z-20 bg-elevated">
          <tr>
            <th class="sticky left-0 z-30 min-w-36 border-b sm:min-w-60 border-default bg-elevated p-2 text-left font-medium text-highlighted">
              Produto
            </th>
            <th class="border-b border-default p-2 text-right font-medium text-muted" title="Unidades do cliente por unidade de estoque">
              Fator
            </th>
            <th class="border-b border-default p-2 text-right font-medium text-muted">
              Preço
            </th>
            <th v-for="(s, i) in stores" :key="i" class="min-w-20 border-b border-default p-2 text-center font-medium" :data-testid="`map-store-${i}`">
              <div class="flex items-start justify-center gap-0.5">
                <div>
                  <span class="block text-xs text-muted">{{ s.code }}</span>
                  <span class="block max-w-24 truncate text-highlighted" :title="s.name">{{ s.name }}</span>
                  <UBadge v-if="!s.storeId" label="nova" size="sm" color="info" variant="subtle" />
                  <NuxtLink v-if="s.saleNumber" :to="`/app/sales?venda=${s.saleId}`" class="block text-xs text-primary hover:underline">venda {{ s.saleNumber }}</NuxtLink>
                </div>
                <UButton v-if="props.editable" icon="i-lucide-x" size="xs" color="neutral" variant="link" :aria-label="`Tirar ${s.name}`" class="-mr-1 p-0" @click="removeStore(i)" />
              </div>
            </th>
            <th class="border-b border-default p-2 text-right font-medium text-highlighted">
              Total
            </th>
            <th class="border-b border-default p-2 text-right font-medium text-highlighted">
              Estoque
            </th>
            <th class="border-b border-default p-2 text-right font-medium text-highlighted">
              Valor
            </th>
            <th v-if="props.editable" class="border-b border-default" />
          </tr>
        </thead>
        <tbody>
          <tr v-for="(l, li) in lines" :key="l.key" class="group" :data-testid="`map-line-${li}`">
            <td class="sticky left-0 z-10 border-b border-default bg-default p-2 align-top group-hover:bg-elevated/40">
              <div v-if="props.editable && (!l.product || !l.known)" class="space-y-1">
                <ProductPicker :model-value="l.product" placeholder="Escolha o produto" :class="!l.product && 'ring-1 ring-error rounded-md'" @update:model-value="pick(l, $event)" />
                <span v-if="l.product && !l.known" class="text-xs text-info">sugestão: confira</span>
              </div>
              <span v-else class="font-medium text-highlighted">{{ l.product?.displayName }}</span>
              <p v-if="l.customerCode || l.customerDescription" class="mt-0.5 truncate text-xs text-muted" :title="l.customerDescription">
                {{ l.customerCode }}<template v-if="l.customerDescription">
                  · {{ l.customerDescription }}
                </template>
              </p>
            </td>
            <td class="border-b border-default p-1 text-right align-top">
              <input v-if="props.editable" :value="l.factor" inputmode="decimal" class="w-14 rounded-md border border-default bg-default px-1.5 py-1 text-right" aria-label="Fator" @change="setNumber(l, 'factor', $event)">
              <span v-else>{{ num(l.factor) }}</span>
            </td>
            <td class="border-b border-default p-1 text-right align-top">
              <input v-if="props.editable" :value="l.unitPrice ?? ''" inputmode="decimal" class="w-20 rounded-md border border-default bg-default px-1.5 py-1 text-right" aria-label="Preço" @change="setNumber(l, 'unitPrice', $event)">
              <span v-else>{{ brl(cents(l.unitPrice)) }}</span>
            </td>
            <td v-for="(_, i) in stores" :key="i" class="border-b border-default p-1 text-right align-top">
              <input
                v-if="props.editable"
                :value="l.quantities[i] ?? ''"
                inputmode="decimal"
                class="w-16 rounded-md border px-1.5 py-1 text-right"
                :class="notMultiple(l, l.quantities[i] ?? null) ? 'border-warning bg-warning/10' : 'border-default bg-default'"
                :aria-label="`${l.product?.displayName ?? 'Produto'} · ${stores[i]?.name}`"
                :title="notMultiple(l, l.quantities[i] ?? null) ? `Não fecha a embalagem de ${num(l.factor)}` : undefined"
                @change="setQty(l, i, $event)"
              >
              <span v-else-if="l.quantities[i]" :class="notMultiple(l, l.quantities[i] ?? null) && 'rounded bg-warning/10 px-1 text-warning'">{{ num(l.quantities[i]!) }}</span>
            </td>
            <td class="border-b border-default p-2 text-right align-top font-medium text-highlighted">
              {{ num(lineQty(l)) }}
            </td>
            <td class="border-b border-default p-2 text-right align-top" :class="short(l) ? 'text-error' : 'text-muted'" :title="l.available != null ? `Disponível no box: ${num(l.available)} ${unitShort(l.stockUnit)}` : undefined">
              {{ num(lineStock(l)) }} {{ unitShort(l.stockUnit) }}
              <span v-if="short(l)" class="block text-xs">tem {{ num(Math.max(0, l.available ?? 0)) }}</span>
            </td>
            <td class="border-b border-default p-2 text-right align-top font-medium text-highlighted">
              {{ brl(lineValue(l)) }}
            </td>
            <td v-if="props.editable" class="border-b border-default p-1 align-top">
              <UButton icon="i-lucide-trash-2" size="xs" color="neutral" variant="ghost" :aria-label="`Tirar a linha ${li + 1}`" @click="removeLine(li)" />
            </td>
          </tr>
        </tbody>
        <tfoot class="sticky bottom-0 z-20 bg-elevated">
          <tr>
            <td class="sticky left-0 z-30 border-t border-default bg-elevated p-2 font-semibold text-highlighted" colspan="3">
              Total por loja
            </td>
            <td v-for="(_, i) in stores" :key="i" class="border-t border-default p-2 text-right text-xs font-medium text-highlighted">
              {{ brl(storeValue(i)) }}
            </td>
            <td class="border-t border-default" colspan="2" />
            <td class="border-t border-default p-2 text-right font-bold text-highlighted" data-testid="map-total">
              {{ brl(total) }}
            </td>
            <td v-if="props.editable" class="border-t border-default" />
          </tr>
        </tfoot>
      </table>
    </div>
    <div v-if="props.editable" class="flex flex-wrap gap-2">
      <UButton label="Adicionar produto" icon="i-lucide-plus" color="neutral" variant="outline" size="sm" data-testid="map-add-line" @click="addLine" />
      <UPopover v-model:open="newStore.open">
        <UButton label="Adicionar loja" icon="i-lucide-store" color="neutral" variant="outline" size="sm" />
        <template #content>
          <form class="flex w-72 flex-col gap-2 p-3" @submit.prevent="addStore">
            <UInput v-model="newStore.code" placeholder="Número da loja (ex.: 63)" />
            <UInput v-model="newStore.name" placeholder="Nome (ex.: Vicente)" />
            <UButton type="submit" label="Adicionar" size="sm" />
          </form>
        </template>
      </UPopover>
    </div>
  </div>
</template>
