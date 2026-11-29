<script setup lang="ts">
import type { FinancialInstitution } from '~/types'

// Campo de banco com busca na lista do Banco Central (código, nome ou ISPB).
// v-model é o banco escolhido ({ ispb, code, name }) ou null.
const model = defineModel<BankChoice | null>({ default: null })

const api = useApi()
const searchTerm = ref('')
const results = ref<FinancialInstitution[]>([])
const loading = ref(false)

// Resultados + o banco já escolhido (para mostrar o nome antes de buscar).
const items = computed(() => {
  const list: BankChoice[] = results.value.map(r => ({ ispb: r.ispb, code: r.code, name: r.name, shortName: r.shortName }))
  if (model.value && !list.some(b => b.ispb === model.value!.ispb)) list.unshift(model.value)
  return list.map(b => ({ ...b, label: bankLabel(b) }))
})

let timer: ReturnType<typeof setTimeout> | undefined
async function search(term: string) {
  loading.value = true
  const { data } = await api.GET('/financial-institutions', { params: { query: { search: term || undefined, limit: 30 } } })
  results.value = (data?.items ?? []) as FinancialInstitution[]
  loading.value = false
}
watch(searchTerm, (term) => {
  clearTimeout(timer)
  timer = setTimeout(() => search(term.trim()), 200)
})
onScopeDispose(() => clearTimeout(timer))

const selected = computed({
  get: () => model.value?.ispb,
  set: (ispb) => {
    const b = items.value.find(i => i.ispb === ispb)
    model.value = b ? { ispb: b.ispb, code: b.code, name: b.name, shortName: b.shortName } : null
  },
})
</script>

<template>
  <USelectMenu
    v-model="selected"
    v-model:search-term="searchTerm"
    :items="items"
    value-key="ispb"
    label-key="label"
    ignore-filter
    :loading="loading"
    placeholder="Escolha o banco"
    data-testid="bank-select"
    :search-input="{ placeholder: 'Número (341), nome ou ISPB' }"
    class="w-full"
    @update:open="(open: boolean) => { if (open && !results.length) search('') }"
  >
    <template #item-label="{ item }">
      <span class="flex min-w-0 items-baseline gap-2">
        <span class="w-8 shrink-0 font-mono text-xs text-muted">{{ item.code ?? '—' }}</span>
        <span class="truncate">{{ item.name }}</span>
      </span>
    </template>
    <template #empty>
      Nenhum banco encontrado
    </template>
  </USelectMenu>
</template>
