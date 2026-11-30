<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'
import type { PriceTable } from '~/types'
import type { ProductUnits } from '~/composables/useProductUnits'

// Tabela de preço (nova ou alterar), numa janela lateral.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ table: PriceTable | null }>()
const emit = defineEmits<{ saved: [PriceTable] }>()

const api = useApi()
const toast = useToast()
const units = useProductUnits()

interface Row { key: number, product: PickedProduct | null, info: ProductUnits | null, unit: string, price: number | null }
let nextKey = 1
const form = reactive({ name: '', adjustment: 0 as number | null, active: true, notes: '' })
const rows = ref<Row[]>([])
const saving = ref(false)
const error = ref('')

watch(open, async (o) => {
  if (!o) return
  error.value = ''
  const t = props.table
  Object.assign(form, { name: t?.name ?? '', adjustment: t ? Number(t.adjustmentPercent) : 0, active: t?.active ?? true, notes: t?.notes ?? '' })
  rows.value = t
    ? await Promise.all(t.items.map(async it => ({
        key: nextKey++,
        product: { id: it.productId, displayName: it.productName },
        info: await units.load(it.productId),
        unit: joinUnit(it.unitKind, it.packagingId),
        price: Number(it.price),
      })))
    : []
})

async function pick(row: Row, p: PickedProduct | null) {
  row.product = p
  row.info = p ? await units.load(p.id) : null
  row.unit = 'stock'
}
function addRow() {
  rows.value.push({ key: nextKey++, product: null, info: null, unit: 'stock', price: null })
}

// Exemplo do ajuste: R$ 100,00 no preço do dia vira quanto.
const example = computed(() => {
  const a = form.adjustment ?? 0
  if (!a) return ''
  const v = 100 * (1 + a / 100)
  return `Ex.: R$ 100,00 no preço do dia sai a ${v.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })} para estes clientes.`
})

async function save() {
  error.value = ''
  if (form.name.trim().length < 2) return void (error.value = 'Informe o nome da tabela')
  const filled = rows.value.filter(r => r.product)
  if (filled.some(r => r.price == null)) return void (error.value = 'Informe o preço de todos os produtos da lista')
  saving.value = true
  const body = {
    name: form.name.trim(),
    adjustmentPercent: String(form.adjustment ?? 0),
    active: form.active,
    notes: form.notes.trim() || undefined,
    items: filled.map(r => ({ productId: r.product!.id, ...splitUnit(r.unit), price: r.price!.toFixed(2) })),
  }
  const t = props.table
  const res = t
    ? await api.PUT('/price-tables/{id}', { params: { path: { id: t.id } }, body: { ...body, version: t.version } })
    : await api.POST('/price-tables', { body })
  saving.value = false
  if (res.error) {
    error.value = apiErrorMessage(res.error)
    return
  }
  toast.add({ title: t ? 'Tabela alterada' : 'Tabela criada', color: 'success' })
  open.value = false
  emit('saved', res.data as PriceTable)
}
</script>

<template>
  <USlideover v-model:open="open" :title="table ? table.name : 'Nova tabela de preço'" :ui="{ content: 'sm:max-w-2xl' }">
    <template #body>
      <form id="price-table-form" class="space-y-4" @submit.prevent="save">
        <div class="grid grid-cols-6 gap-3">
          <UFormField label="Nome" class="col-span-6 sm:col-span-4">
            <UInput v-model="form.name" placeholder="Ex.: Atacado, Rede de mercados" class="w-full" />
          </UFormField>
          <UFormField label="Ajuste (%)" help="−5 = 5% abaixo do preço do dia" class="col-span-6 sm:col-span-2">
            <UInputNumber v-model="form.adjustment" :step-snapping="false" :min="-100" :max="100" :step="1" :format-options="{ maximumFractionDigits: 2, signDisplay: 'exceptZero' }" class="w-full" aria-label="Ajuste sobre o preço do dia" />
          </UFormField>
          <p v-if="example" class="col-span-6 text-sm text-muted">
            {{ example }}
          </p>
          <UFormField label="Observações" class="col-span-6">
            <UInput v-model="form.notes" class="w-full" />
          </UFormField>
          <UCheckbox v-if="table" v-model="form.active" label="Ativa (inativa: os clientes voltam ao preço do dia)" class="col-span-6" />
        </div>

        <div class="space-y-2">
          <p class="text-sm font-medium text-highlighted">
            Preços próprios
          </p>
          <p class="text-sm text-muted">
            Valem no lugar do preço do dia (sem o ajuste). Os outros produtos seguem o preço do dia com o ajuste.
          </p>
          <ul class="space-y-2">
            <li v-for="(r, i) in rows" :key="r.key" class="grid grid-cols-12 gap-2 rounded-lg border border-default p-2" data-testid="table-row">
              <div class="col-span-12 sm:col-span-6">
                <ProductPicker :model-value="r.product" data-testid="table-product" @update:model-value="pick(r, $event)" />
              </div>
              <div class="col-span-5 sm:col-span-2">
                <USelect v-model="r.unit" :items="units.options(r.info)" :disabled="!r.info" class="w-full" aria-label="Vendido por" />
              </div>
              <div class="col-span-5 sm:col-span-3">
                <UInputNumber v-model="r.price" :step-snapping="false" :min="0" :step="1" :format-options="{ style: 'currency', currency: 'BRL' }" placeholder="Preço" class="w-full" aria-label="Preço" />
              </div>
              <div class="col-span-2 flex justify-end sm:col-span-1">
                <UButton icon="i-lucide-trash-2" color="neutral" variant="ghost" aria-label="Tirar" @click="rows.splice(i, 1)" />
              </div>
            </li>
          </ul>
          <UButton label="Preço próprio" icon="i-lucide-plus" color="neutral" variant="outline" size="sm" data-testid="add-table-row" @click="addRow" />
        </div>
        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      </form>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
        <UButton type="submit" form="price-table-form" label="Salvar" icon="i-lucide-check" :loading="saving" />
      </div>
    </template>
  </USlideover>
</template>
