<script setup lang="ts">
import type { Supplier } from '~/types'

// Adicionar vários produtos ao fornecedor de uma vez: marca na lista (com busca
// e filtro por categoria) e aplica a mesma safra, modalidade e preferência a
// todos. Os que já são dele aparecem marcados e travados.
const props = defineProps<{ supplier: Supplier, linkedIds: number[], supplierMode: string }>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ done: [] }>()

const api = useApi()
const toast = useToast()

type Category = keyof typeof productCategoryLabels
interface Row { id: number, displayName: string, category: Category }

const products = ref<Row[]>([])
const loading = ref(false)
const loadError = ref('')
const search = ref('')
const category = ref<Category | 'all'>('all')
const selected = ref<Set<number>>(new Set())

const months = ref<number[]>([])
const mode = ref<'inherit' | 'direct' | 'consignment'>('inherit')
const commission = ref('')
const commissionError = ref('')
const preferred = ref(false)
const notes = ref('')
const saving = ref(false)

// Carrega todos os produtos ativos, de 100 em 100 (o máximo da API).
async function load() {
  loading.value = true
  loadError.value = ''
  const rows: Row[] = []
  for (let offset = 0; ; offset += 100) {
    const { data, error } = await api.GET('/products', { params: { query: { limit: 100, offset } } })
    if (error) {
      loadError.value = apiErrorMessage(error)
      break
    }
    rows.push(...data.items.map(p => ({ id: p.id, displayName: p.displayName, category: p.category as Category })))
    if (rows.length >= data.total || !data.items.length) break
  }
  products.value = rows
  loading.value = false
}

watch(open, (v) => {
  if (!v) return
  search.value = ''
  category.value = 'all'
  selected.value = new Set()
  months.value = []
  mode.value = 'inherit'
  commission.value = ''
  commissionError.value = ''
  preferred.value = false
  notes.value = ''
  load()
})

const linked = computed(() => new Set(props.linkedIds))

function normalize(s: string) {
  return s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
}
const filtered = computed(() => {
  const term = normalize(search.value.trim())
  return products.value.filter(p =>
    (category.value === 'all' || p.category === category.value)
    && (!term || normalize(p.displayName).includes(term)))
})
// Só os que ainda podem ser marcados (não são do fornecedor).
const selectable = computed(() => filtered.value.filter(p => !linked.value.has(p.id)))
const allFilteredSelected = computed(() =>
  selectable.value.length > 0 && selectable.value.every(p => selected.value.has(p.id)))

function toggle(id: number) {
  const s = new Set(selected.value)
  if (s.has(id)) s.delete(id)
  else s.add(id)
  selected.value = s
}
function toggleAllFiltered() {
  const s = new Set(selected.value)
  if (allFilteredSelected.value) selectable.value.forEach(p => s.delete(p.id))
  else selectable.value.forEach(p => s.add(p.id))
  selected.value = s
}

const categoryItems = computed(() => {
  const present = new Set(products.value.map(p => p.category))
  return [
    { value: 'all', label: 'Todas as categorias' },
    ...(Object.keys(productCategoryLabels) as Category[])
      .filter(c => present.has(c))
      .map(c => ({ value: c, label: productCategoryLabels[c] })),
  ]
})
const modeItems = computed(() => [
  { value: 'inherit', label: `Padrão do fornecedor (${props.supplierMode})` },
  { value: 'direct', label: 'Compra direta' },
  { value: 'consignment', label: 'Consignação' },
])

function toggleMonth(m: number) {
  months.value = months.value.includes(m) ? months.value.filter(x => x !== m) : [...months.value, m].sort((a, b) => a - b)
}

async function save() {
  commissionError.value = ''
  let comm: string | undefined
  if (mode.value === 'consignment') {
    const c = parseDecimalInput(commission.value, 4)
    if (c === null || Number(c) < 0 || Number(c) > 100) {
      commissionError.value = 'Informe a comissão (0 a 100%)'
      return
    }
    comm = c
  }
  saving.value = true
  const { data, error } = await api.POST('/suppliers/{id}/products/bulk', {
    params: { path: { id: props.supplier.id } },
    body: {
      productIds: [...selected.value],
      months: months.value,
      purchaseMode: mode.value === 'inherit' ? undefined : mode.value,
      consignmentCommission: comm,
      preferred: preferred.value,
      notes: notes.value.trim() || undefined,
    },
  })
  saving.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  const n = data.added
  toast.add({
    title: n === 1 ? '1 produto adicionado' : `${n} produtos adicionados`,
    description: data.skipped ? `${data.skipped} já eram deste fornecedor.` : undefined,
    color: 'success',
  })
  open.value = false
  emit('done')
}
</script>

<template>
  <UModal
    v-model:open="open"
    title="Adicionar vários produtos"
    :description="`Marque o que ${supplier.tradeName || supplier.legalName} fornece. A safra e a modalidade abaixo valem para todos.`"
    :ui="{ content: 'sm:max-w-2xl' }"
  >
    <template #body>
      <div class="space-y-4">
        <div class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_12rem]">
          <UInput v-model="search" icon="i-lucide-search" placeholder="Buscar produto" class="w-full" data-testid="bulk-search" />
          <USelect v-model="category" :items="categoryItems" class="w-full" data-testid="bulk-category" />
        </div>

        <UAlert v-if="loadError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="loadError" />

        <div class="overflow-hidden rounded-xl border border-default">
          <div class="flex items-center justify-between gap-2 border-b border-default bg-elevated/50 px-3 py-2">
            <UCheckbox
              :model-value="allFilteredSelected"
              :disabled="!selectable.length"
              :label="search || category !== 'all' ? 'Marcar todos os filtrados' : 'Marcar todos'"
              data-testid="bulk-all"
              @update:model-value="toggleAllFiltered"
            />
            <span class="text-sm text-muted" data-testid="bulk-count">
              {{ selected.size }} {{ selected.size === 1 ? 'marcado' : 'marcados' }}
            </span>
          </div>
          <div v-if="loading" class="space-y-2 p-3">
            <USkeleton v-for="i in 6" :key="i" class="h-6 w-full" />
          </div>
          <p v-else-if="!filtered.length" class="p-4 text-center text-sm text-muted">
            Nenhum produto encontrado.
          </p>
          <ul v-else class="max-h-72 divide-y divide-default overflow-y-auto">
            <li v-for="p in filtered" :key="p.id">
              <label
                class="flex cursor-pointer items-center gap-3 px-3 py-2 hover:bg-elevated/50"
                :class="linked.has(p.id) && 'cursor-default opacity-60'"
              >
                <UCheckbox
                  :model-value="linked.has(p.id) || selected.has(p.id)"
                  :disabled="linked.has(p.id)"
                  :aria-label="p.displayName"
                  @update:model-value="toggle(p.id)"
                />
                <span class="min-w-0 flex-1 truncate text-sm text-highlighted">{{ p.displayName }}</span>
                <span v-if="linked.has(p.id)" class="shrink-0 text-xs text-muted">já é dele</span>
                <span v-else class="shrink-0 text-xs text-muted">{{ productCategoryLabels[p.category] }}</span>
              </label>
            </li>
          </ul>
        </div>

        <UFormField label="Safra" :help="months.length ? formatMonths(months) : 'Nenhum mês marcado = tem o ano todo'">
          <div class="grid grid-cols-6 gap-1.5">
            <UButton
              v-for="(name, i) in monthShort"
              :key="name"
              :label="name"
              size="sm"
              :color="months.includes(i + 1) ? 'primary' : 'neutral'"
              :variant="months.includes(i + 1) ? 'solid' : 'outline'"
              class="justify-center capitalize"
              :aria-pressed="months.includes(i + 1)"
              @click="toggleMonth(i + 1)"
            />
          </div>
        </UFormField>

        <div class="grid grid-cols-1 gap-4 sm:grid-cols-[1fr_8rem]">
          <UFormField label="Modalidade" class="min-w-0">
            <USelect v-model="mode" :items="modeItems" class="w-full min-w-0" :ui="{ value: 'truncate' }" />
          </UFormField>
          <UFormField v-if="mode === 'consignment'" label="Comissão" required :error="commissionError || undefined">
            <UInput v-model="commission" inputmode="decimal" placeholder="12,5" class="w-full">
              <template #trailing>
                <span class="text-xs text-muted">%</span>
              </template>
            </UInput>
          </UFormField>
        </div>

        <USwitch v-model="preferred" label="Fornecedor preferencial destes produtos" description="Aparecem primeiro na hora de comprar" />

        <UFormField label="Observações">
          <UTextarea v-model="notes" :rows="2" placeholder="Ex.: chega terça e sexta" class="w-full" />
        </UFormField>

        <p class="text-xs text-muted">
          Depois dá para ajustar cada produto (safra, nome na nota dele) pelo menu da linha.
        </p>
      </div>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
        <UButton
          :label="selected.size ? `Adicionar ${selected.size}` : 'Adicionar'"
          :disabled="!selected.size"
          :loading="saving"
          data-testid="bulk-save"
          @click="save"
        />
      </div>
    </template>
  </UModal>
</template>
