<script setup lang="ts">
import type { CustomerProductCode } from '~/types'
import type { PickedProduct } from '~/components/ProductPicker.vue'

// O produto como o cliente chama: o código e a descrição no sistema dele e o
// nosso produto. O fator é quantas unidades dele (kg, unidade) formam uma
// unidade nossa de estoque: a caixa de 20 kg = 20. Aprendido ao gravar um mapa.
const props = defineProps<{ customerId: number, canEdit: boolean }>()
const emit = defineEmits<{ count: [n: number] }>()

const api = useApi()
const toast = useToast()

const { data, refresh } = useAsyncData(`customer-codes-${props.customerId}`, async () => {
  const { data } = await api.GET('/customers/{id}/product-codes', { params: { path: { id: props.customerId } } })
  return (data?.items ?? []) as CustomerProductCode[]
})
watch(data, d => emit('count', d?.length ?? 0), { immediate: true })
useLiveRefresh('customers', refresh)

const search = ref('')
const filtered = computed(() => {
  const t = search.value.trim().toLowerCase()
  if (!t) return data.value ?? []
  return (data.value ?? []).filter(c => `${c.customerCode} ${c.customerDescription ?? ''} ${c.productName}`.toLowerCase().includes(t))
})

const open = ref(false)
const saving = ref(false)
const form = reactive({ code: '', description: '', product: null as PickedProduct | null, factor: 1 as number | null })
function openNew(c?: CustomerProductCode) {
  Object.assign(form, c
    ? { code: c.customerCode, description: c.customerDescription ?? '', product: { id: c.productId, displayName: c.productName }, factor: Number(c.factor) }
    : { code: '', description: '', product: null, factor: 1 })
  open.value = true
}
async function save() {
  if (!form.code.trim() || !form.product || !form.factor || form.factor <= 0) return void toast.add({ title: 'Informe o código, o produto e o fator', color: 'error' })
  saving.value = true
  const { error } = await api.POST('/customers/{id}/product-codes', {
    params: { path: { id: props.customerId } },
    body: { customerCode: form.code.trim(), customerDescription: form.description.trim() || undefined, productId: form.product.id, factor: String(form.factor) },
  })
  saving.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  open.value = false
  await refresh()
}
async function remove(c: CustomerProductCode) {
  const { error } = await api.DELETE('/customers/{id}/product-codes/{productLinkId}', { params: { path: { id: props.customerId, productLinkId: c.id } } })
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  await refresh()
}
const unitShort = (u: string) => (stockUnitShort as Record<string, string>)[u] ?? u
</script>

<template>
  <div class="mx-auto w-full max-w-4xl space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <UInput v-model="search" icon="i-lucide-search" placeholder="Código, descrição ou produto" class="w-full sm:w-72" />
      <UButton v-if="canEdit" label="Adicionar código" icon="i-lucide-plus" @click="openNew()" />
    </div>
    <UEmpty
      v-if="!data?.length"
      icon="i-lucide-barcode"
      title="Nenhum código"
      description="Os códigos aparecem sozinhos quando um mapa deste cliente é gravado: na próxima planilha, o produto já vem reconhecido."
    />
    <ul v-else class="divide-y divide-default overflow-hidden rounded-2xl border border-default bg-default" data-testid="code-list">
      <li v-for="c in filtered" :key="c.id" class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 p-3 sm:grid-cols-[9rem_minmax(0,1fr)_minmax(0,1fr)_6rem_auto]">
        <span class="font-mono text-sm text-highlighted">{{ c.customerCode }}</span>
        <span class="hidden truncate text-sm text-muted sm:block">{{ c.customerDescription }}</span>
        <span class="col-span-2 truncate text-sm font-medium text-highlighted sm:col-span-1">{{ c.productName }}</span>
        <span class="text-xs text-muted">{{ Number(c.factor).toLocaleString('pt-BR') }} por {{ unitShort(c.stockUnit) }}</span>
        <div v-if="canEdit" class="flex justify-end">
          <UButton icon="i-lucide-pencil" color="neutral" variant="ghost" size="sm" :aria-label="`Editar ${c.customerCode}`" @click="openNew(c)" />
          <UButton icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" :aria-label="`Esquecer ${c.customerCode}`" @click="remove(c)" />
        </div>
      </li>
    </ul>

    <UModal v-model:open="open" title="Código do cliente">
      <template #body>
        <form id="code-form" class="space-y-4" @submit.prevent="save">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
            <UFormField label="Código dele" required>
              <UInput v-model="form.code" placeholder="1632-147" class="w-full" />
            </UFormField>
            <UFormField label="Descrição dele">
              <UInput v-model="form.description" placeholder="HF.ABACATE KG" class="w-full" />
            </UFormField>
          </div>
          <UFormField label="Nosso produto" required>
            <ProductPicker v-model="form.product" />
          </UFormField>
          <UFormField label="Fator" help="Unidades dele por unidade nossa de estoque (caixa de 20 kg = 20; mesma unidade = 1)" required>
            <UInputNumber v-model="form.factor" :min="0.001" :step="1" :format-options="{ maximumFractionDigits: 3 }" class="w-full sm:w-40" />
          </UFormField>
        </form>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
          <UButton type="submit" form="code-form" label="Salvar" :loading="saving" />
        </div>
      </template>
    </UModal>
  </div>
</template>
