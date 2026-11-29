<script setup lang="ts">
// Escolha de um cliente ou fornecedor com busca na API.
//   <PartySelect v-model="partyId" source="customers" />
// v-model é o id; current é o já escolhido (nome), para aparecer antes de buscar.
const model = defineModel<number | null>({ default: null })
const props = defineProps<{
  source: 'customers' | 'suppliers'
  current?: { id: number, name: string } | null
  placeholder?: string
}>()

const api = useApi()
const searchTerm = ref('')
const results = ref<{ id: number, name: string }[]>([])
const loading = ref(false)

const items = computed(() => {
  const list = [...results.value]
  if (props.current && !list.some(p => p.id === props.current!.id)) list.unshift(props.current)
  return [{ id: null as number | null, name: 'Nenhum' }, ...list]
})

let timer: ReturnType<typeof setTimeout> | undefined
async function search(term: string) {
  loading.value = true
  const query = { search: term || undefined, limit: 20 }
  const res = props.source === 'customers'
    ? await api.GET('/customers', { params: { query } })
    : await api.GET('/suppliers', { params: { query } })
  const rows = (res.data?.items ?? []) as { id: number, legalName: string, tradeName?: string | null }[]
  results.value = rows.map(r => ({ id: r.id, name: r.tradeName || r.legalName }))
  loading.value = false
}
watch(searchTerm, (term) => {
  clearTimeout(timer)
  timer = setTimeout(() => search(term.trim()), 250)
})
onScopeDispose(() => clearTimeout(timer))
</script>

<template>
  <USelectMenu
    v-model="model"
    v-model:search-term="searchTerm"
    :items="items"
    value-key="id"
    label-key="name"
    ignore-filter
    :loading="loading"
    :placeholder="placeholder ?? (source === 'customers' ? 'Escolha o cliente' : 'Escolha o fornecedor')"
    :search-input="{ placeholder: 'Digite o nome' }"
    class="w-full"
    @update:open="(open: boolean) => { if (open && !results.length) search('') }"
  >
    <template #empty>
      Ninguém encontrado
    </template>
  </USelectMenu>
</template>
