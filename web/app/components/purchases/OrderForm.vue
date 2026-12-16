<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'
import type { PurchaseOrder } from '~/types'

// Fazer ou alterar um pedido de compra: fornecedor, box que recebe, quando
// entrega e o que se pede de cada produto (com o custo combinado, se houver).
// Só dá para alterar enquanto nada chegou.
const props = defineProps<{ order?: PurchaseOrder | null }>()

const api = useApi()
const toast = useToast()
const route = useRoute()
const boxes = useUnits()

const form = reactive({
  supplierId: props.order?.supplier.id ?? null as number | null,
  unitId: props.order?.unit.id ?? boxes.current.value ?? undefined as number | undefined,
  expectedOn: props.order?.expectedOn ?? '',
  purchaseMode: (props.order?.purchaseMode ?? 'direct') as 'direct' | 'consignment',
  commission: props.order?.consignmentCommission != null ? Number(props.order.consignmentCommission) : null as number | null,
  notes: props.order?.notes ?? '',
})
interface Line { key: number, product: PickedProduct | null, stockUnit: string, quantity: number | null, unitCost: number | null, notes: string }
let nextKey = 1
const newLine = (): Line => ({ key: nextKey++, product: null, stockUnit: '', quantity: null, unitCost: null, notes: '' })
const lines = ref<Line[]>(props.order
  ? props.order.lines.map(l => ({ key: nextKey++, product: { id: l.product.id, displayName: l.product.name }, stockUnit: l.stockUnit, quantity: Number(l.quantity), unitCost: l.unitCost != null ? Number(l.unitCost) : null, notes: l.notes ?? '' }))
  : [newLine()])

// Vindo da reposição: ?produtos=12:5,13:8 (produto:quantidade) e ?fornecedor=ID.
onMounted(async () => {
  if (props.order) return
  const sup = Number(route.query.fornecedor)
  if (sup) form.supplierId = sup
  const unit = Number(route.query.box)
  if (unit) form.unitId = unit
  const raw = String(route.query.produtos ?? '')
  if (!raw) return
  const wanted = raw.split(',').map(p => p.split(':').map(Number)).filter(([id, q]) => id && q) as [number, number][]
  const found: Line[] = []
  for (const [id, q] of wanted) {
    const { data } = await api.GET('/products/{id}', { params: { path: { id } } })
    if (data) found.push({ key: nextKey++, product: { id, displayName: [data.name, data.variety, data.grade ? `(${data.grade})` : ''].filter(Boolean).join(' ') }, stockUnit: data.stockUnit, quantity: q, unitCost: null, notes: '' })
  }
  if (found.length) lines.value = found
})

// Fornecedor escolhido (pedido novo): a modalidade e a comissão vêm do cadastro.
watch(() => form.supplierId, async (id) => {
  if (!id || props.order) return
  const { data } = await api.GET('/suppliers/{id}', { params: { path: { id } } })
  if (!data) return
  form.purchaseMode = data.defaultPurchaseMode
  form.commission = data.consignmentCommission != null ? Number(data.consignmentCommission) : null
})
async function pick(l: Line, p: PickedProduct | null) {
  l.product = p
  l.stockUnit = ''
  if (!p) return
  const { data } = await api.GET('/products/{id}', { params: { path: { id: p.id } } })
  l.stockUnit = data?.stockUnit ?? ''
}
const unit = (l: Line) => stockUnitShort[l.stockUnit as keyof typeof stockUnitShort] ?? ''
const chosen = computed(() => lines.value.map(l => l.product?.id).filter(Boolean) as number[])
const total = computed(() => form.purchaseMode !== 'direct' ? 0 : lines.value.reduce((s, l) => s + (l.quantity ?? 0) * (l.unitCost ?? 0), 0))
const money = (n: number) => n.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

const saving = ref(false)
const error = ref('')
async function save() {
  error.value = ''
  if (!form.supplierId) return void (error.value = 'Escolha o fornecedor')
  const filled = lines.value.filter(l => l.product)
  if (!filled.length) return void (error.value = 'Adicione pelo menos um produto')
  if (filled.some(l => !l.quantity || l.quantity <= 0)) return void (error.value = 'Informe a quantidade de cada produto')
  if (form.purchaseMode === 'consignment' && form.commission == null) return void (error.value = 'Informe a comissão da consignação')
  const body = {
    supplierId: form.supplierId,
    unitId: form.unitId ?? undefined,
    expectedOn: form.expectedOn || undefined,
    purchaseMode: form.purchaseMode,
    consignmentCommission: form.purchaseMode === 'consignment' ? String(form.commission) : undefined,
    notes: form.notes.trim() || undefined,
    lines: filled.map(l => ({
      productId: l.product!.id,
      quantity: String(l.quantity),
      unitCost: form.purchaseMode === 'direct' && l.unitCost != null ? l.unitCost.toFixed(2) : undefined,
      notes: l.notes.trim() || undefined,
    })),
  }
  saving.value = true
  const res = props.order
    ? await api.PUT('/purchases/{id}', { params: { path: { id: props.order.id } }, body: { ...body, version: props.order.version } })
    : await api.POST('/purchases', { body })
  saving.value = false
  if (res.error) return void (error.value = apiErrorMessage(res.error))
  dirty = false
  toast.add({ title: props.order ? `Pedido ${res.data.code} alterado` : `Pedido ${res.data.code} feito`, color: 'success' })
  await navigateTo(`/app/purchases/${res.data.id}`)
}
let dirty = true
useUnsavedChangesGuard(() => dirty && !saving.value && lines.value.some(l => l.product))
</script>

<template>
  <UDashboardPanel id="purchase-form">
    <template #header>
      <AppNavbar :title="order ? `Alterar pedido ${order.code}` : 'Novo pedido de compra'">
        <template #right>
          <UButton :label="order ? 'Salvar' : 'Fazer pedido'" icon="i-lucide-check" :loading="saving" @click="save" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <form class="mx-auto w-full max-w-5xl space-y-5" @submit.prevent="save">
        <UPageCard variant="subtle">
          <div class="grid grid-cols-6 gap-3">
            <UFormField label="Fornecedor" class="col-span-6 sm:col-span-4">
              <PartySelect v-model="form.supplierId" source="suppliers" :current="order ? order.supplier : null" placeholder="Buscar fornecedor" data-testid="po-supplier" />
            </UFormField>
            <UFormField v-if="boxes.multi.value" label="Box que recebe" class="col-span-6 sm:col-span-2">
              <USelect v-model="form.unitId" :items="boxes.items()" class="w-full" />
            </UFormField>
            <UFormField label="Entrega prevista" class="col-span-6 sm:col-span-2">
              <UInput v-model="form.expectedOn" type="date" class="w-full" data-testid="po-expected" />
            </UFormField>
            <UFormField label="Modalidade" class="col-span-6 sm:col-span-2">
              <URadioGroup v-model="form.purchaseMode" orientation="horizontal" :items="Object.entries(purchaseModeLabels).map(([value, label]) => ({ value, label }))" />
            </UFormField>
            <UFormField v-if="form.purchaseMode === 'consignment'" label="Comissão (%)" class="col-span-3 sm:col-span-1">
              <UInputNumber v-model="form.commission" :step-snapping="false" :min="0" :max="100" :step="1" :format-options="{ maximumFractionDigits: 2 }" class="w-full" aria-label="Comissão" />
            </UFormField>
          </div>
        </UPageCard>

        <UPageCard title="Produtos" description="Quantidade na unidade de estoque (caixa, saco...). O custo é o combinado com o fornecedor, se houver." variant="subtle">
          <ul class="space-y-3">
            <li v-for="(l, i) in lines" :key="l.key" class="grid grid-cols-12 gap-2 rounded-xl border border-default bg-default p-3" data-testid="po-line">
              <div class="col-span-12 lg:col-span-5">
                <ProductPicker :model-value="l.product" :exclude="chosen" data-testid="po-product" @update:model-value="pick(l, $event)" />
              </div>
              <div class="col-span-6 sm:col-span-4 lg:col-span-2">
                <UInputNumber v-model="l.quantity" :step-snapping="false" :min="0" :step="1" :format-options="{ maximumFractionDigits: 3 }" :placeholder="unit(l) ? `Qtd. (${unit(l)})` : 'Quantidade'" class="w-full" aria-label="Quantidade" data-testid="po-qty" />
              </div>
              <div v-if="form.purchaseMode === 'direct'" class="col-span-6 sm:col-span-4 lg:col-span-2">
                <MoneyInput v-model="l.unitCost" :placeholder="unit(l) ? `Custo / ${unit(l)}` : 'Custo / un.'" class="w-full" aria-label="Custo combinado" />
              </div>
              <div class="col-span-10 sm:col-span-3 lg:col-span-2">
                <UInput v-model="l.notes" placeholder="Observação" maxlength="300" class="w-full" aria-label="Observação da linha" />
              </div>
              <div class="col-span-2 flex justify-end lg:col-span-1">
                <UButton v-if="lines.length > 1" icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" aria-label="Tirar" @click="lines.splice(i, 1)" />
              </div>
            </li>
          </ul>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <UButton label="Adicionar produto" icon="i-lucide-plus" color="neutral" variant="outline" class="w-fit" data-testid="po-add" @click="lines.push(newLine())" />
            <p v-if="total" class="text-sm text-muted">
              Total combinado: <span class="font-semibold text-highlighted">{{ money(total) }}</span>
            </p>
          </div>
        </UPageCard>

        <UFormField label="Observações para o fornecedor">
          <UTextarea v-model="form.notes" :rows="2" autoresize class="w-full" maxlength="1000" />
        </UFormField>
        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
        <div class="flex justify-end">
          <UButton type="submit" :label="order ? 'Salvar' : 'Fazer pedido'" icon="i-lucide-check" size="lg" :loading="saving" data-testid="po-save" />
        </div>
      </form>
    </template>
  </UDashboardPanel>
</template>
