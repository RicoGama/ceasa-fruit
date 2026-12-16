<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'
import type { ProductUnits } from '~/composables/useProductUnits'
import type { PurchaseOrder } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock.edit' })
useHead({ title: 'Entrada de mercadoria · CEASA Fruit' })

// Entrada de mercadoria: chegou a carga do fornecedor. Cada produto vira um
// lote, com a cor do dia de hoje, e depois imprime as etiquetas das pilhas.
// Com mais de um box, a carga entra no box escolhido (o atual, no topo do
// menu) e os locais são os dele.

const api = useApi()
const toast = useToast()
const units = useProductUnits()

const today = () => new Date().toLocaleDateString('sv-SE')
const form = reactive({
  supplierId: null as number | null,
  receivedOn: today(),
  purchaseMode: 'direct' as 'direct' | 'consignment',
  commission: null as number | null,
  documentNumber: '',
  notes: '',
})
interface Line { key: number, product: PickedProduct | null, info: ProductUnits | null, quantity: number | null, weightKg: number | null, weightAuto: boolean, unitCost: number | null, locationId: number | undefined, hold: boolean, holdReason: string, poLineId?: number }
let nextKey = 1

const boxes = useUnits()
const unitId = ref<number | undefined>(boxes.current.value ?? undefined)
watch(boxes.current, (v) => { if (!unitId.value) unitId.value = v ?? undefined })
const { data: locations } = await useAsyncData('stock-locations-active', async () => {
  const { data } = await api.GET('/stock-locations')
  return (data?.items ?? []).filter(l => l.active)
})
const boxLocations = computed(() => (locations.value ?? []).filter(l => !unitId.value || l.unitId === unitId.value))
const defaultLocation = computed(() => boxLocations.value.find(l => l.isDefault)?.id)
const locationItems = computed(() => boxLocations.value.map(l => ({ value: l.id, label: l.name })))
// Trocou de box: as linhas vão para o local padrão do box novo.
watch(unitId, () => { for (const l of lines.value) l.locationId = defaultLocation.value })
const newLine = (): Line => ({ key: nextKey++, product: null, info: null, quantity: null, weightKg: null, weightAuto: true, unitCost: null, locationId: defaultLocation.value, hold: false, holdReason: '' })
const lines = ref<Line[]>([newLine()])

// Recebendo um pedido de compra (?pedido=ID): fornecedor, box, modalidade e o
// que falta chegar de cada produto já vêm preenchidos.
const purchase = ref<PurchaseOrder | null>(null)
onMounted(async () => {
  const pid = Number(useRoute().query.pedido)
  if (!pid) return
  const { data } = await api.GET('/purchases/{id}', { params: { path: { id: pid } } })
  if (!data) return
  purchase.value = data as PurchaseOrder
  form.supplierId = data.supplier.id
  unitId.value = data.unit.id
  form.purchaseMode = data.purchaseMode
  form.commission = data.consignmentCommission != null ? Number(data.consignmentCommission) : null
  const pending = data.lines.filter(l => Number(l.pending) > 0)
  const built: Line[] = []
  for (const l of pending) {
    const line = newLine()
    line.product = { id: l.product.id, displayName: l.product.name }
    line.info = await units.load(l.product.id)
    line.quantity = Number(l.pending)
    line.weightKg = estimatedWeight(line)
    line.unitCost = l.unitCost != null ? Number(l.unitCost) : null
    line.poLineId = l.id
    built.push(line)
  }
  if (built.length) lines.value = built
})

// Fornecedor escolhido: a modalidade e a comissão vêm do cadastro dele.
watch(() => form.supplierId, async (id) => {
  if (!id || purchase.value?.supplier.id === id) return
  const { data } = await api.GET('/suppliers/{id}', { params: { path: { id } } })
  if (!data) return
  form.purchaseMode = data.defaultPurchaseMode
  form.commission = data.consignmentCommission != null ? Number(data.consignmentCommission) : null
})

async function pick(line: Line, p: PickedProduct | null) {
  line.product = p
  line.info = p ? await units.load(p.id) : null
  line.weightAuto = true
  line.weightKg = estimatedWeight(line)
}

// Peso: vem preenchido com quantidade × peso médio do cadastro (estimado).
// Se a pessoa pesou e corrige, o valor dela fica e para de recalcular.
function estimatedWeight(l: Line): number | null {
  if (!l.info || !l.quantity) return null
  if (l.info.stockUnit === 'kg') return l.quantity
  if (!l.info.nominalWeightKg) return null
  return Math.round(l.quantity * Number(l.info.nominalWeightKg) * 1000) / 1000
}
function setQuantity(l: Line, v: number | null | undefined) {
  l.quantity = v ?? null
  if (l.weightAuto) l.weightKg = estimatedWeight(l)
}
function setWeight(l: Line, v: number | null | undefined) {
  const w = v ?? null
  if (w === l.weightKg) return // o campo também avisa quando o valor muda por fora
  l.weightKg = w
  l.weightAuto = false
}
// Entrou no peso estimado (com Tab ou clique): seleciona tudo, para o que
// a pessoa digitar substituir o estimado em vez de grudar nele. Espera a tela
// atualizar, porque sair da quantidade acabou de recalcular o peso.
function selectEstimate(l: Line, e: FocusEvent) {
  const el = e.target as HTMLInputElement
  if (l.weightAuto && el?.select) setTimeout(() => el.select(), 0)
}
function useEstimate(l: Line) {
  l.weightAuto = true
  l.weightKg = estimatedWeight(l)
}
const kg = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 3 })
function weightHint(l: Line) {
  if (!l.info || l.info.stockUnit === 'kg') return ''
  if (!l.info.nominalWeightKg) return l.quantity ? 'Produto sem peso médio no cadastro: informe o peso, se souber' : ''
  if (l.weightAuto && l.weightKg) return `Peso estimado: ${kg(l.quantity!)} ${unit(l)} × ${kg(Number(l.info.nominalWeightKg))} kg (peso médio do cadastro). Se pesou, corrija.`
  return avgHint(l)
}
const unit = (l: Line) => l.info ? stockUnitShort[l.info.stockUnit] : ''
function expiryHint(l: Line) {
  if (!l.info) return ''
  if (!l.info.shelfLifeDays) return 'Produto sem validade cadastrada'
  const d = new Date(`${form.receivedOn}T12:00:00`)
  d.setDate(d.getDate() + l.info.shelfLifeDays)
  return `Vence ${d.toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' })} (${l.info.shelfLifeDays} ${l.info.shelfLifeDays === 1 ? 'dia' : 'dias'})`
}
const avgHint = (l: Line) => l.weightKg && l.quantity ? `≈ ${(l.weightKg / l.quantity).toLocaleString('pt-BR', { maximumFractionDigits: 2 })} kg por ${unit(l)}` : ''
const { get: dayColor } = useDayColors()
const weekday = computed(() => ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday'][new Date(`${form.receivedOn}T12:00:00`).getDay()]!)

const saving = ref(false)
const error = ref('')
async function save() {
  error.value = ''
  if (!form.supplierId) return void (error.value = 'Escolha o fornecedor')
  const filled = lines.value.filter(l => l.product)
  if (!filled.length) return void (error.value = 'Adicione pelo menos um produto')
  if (filled.some(l => !l.quantity || l.quantity <= 0)) return void (error.value = 'Informe a quantidade de cada produto')
  if (form.purchaseMode === 'consignment' && form.commission == null) return void (error.value = 'Informe a comissão da consignação')
  saving.value = true
  const { data, error: err } = await api.POST('/stock/entries', {
    body: {
      supplierId: form.supplierId,
      unitId: unitId.value ?? undefined,
      receivedOn: form.receivedOn,
      purchaseMode: form.purchaseMode,
      consignmentCommission: form.purchaseMode === 'consignment' ? String(form.commission) : undefined,
      documentNumber: form.documentNumber.trim() || undefined,
      notes: form.notes.trim() || undefined,
      purchaseOrderId: purchase.value && purchase.value.supplier.id === form.supplierId ? purchase.value.id : undefined,
      lines: filled.map(l => ({
        productId: l.product!.id,
        quantity: String(l.quantity),
        weightKg: l.weightKg ? String(l.weightKg) : undefined,
        unitCost: form.purchaseMode === 'direct' && l.unitCost != null ? l.unitCost.toFixed(2) : undefined,
        locationId: l.locationId,
        holdReason: l.hold ? (l.holdReason.trim() || 'Avaliação no recebimento') : undefined,
        purchaseOrderLineId: purchase.value && purchase.value.supplier.id === form.supplierId ? l.poLineId : undefined,
      })),
    },
  })
  saving.value = false
  if (err) return void (error.value = apiErrorMessage(err))
  dirtyGuard = false
  toast.add({ title: `Entrada registrada: ${data.lots.length} ${data.lots.length === 1 ? 'lote' : 'lotes'}`, color: 'success' })
  await navigateTo(`/app/stock/entries/${data.id}`)
}
let dirtyGuard = true
useUnsavedChangesGuard(() => dirtyGuard && !saving.value && lines.value.some(l => l.product))
</script>

<template>
  <UDashboardPanel id="stock-entry-new">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton label="Registrar entrada" icon="i-lucide-check" :loading="saving" @click="save" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <form class="mx-auto w-full max-w-5xl space-y-5" @submit.prevent="save">
        <UAlert
          v-if="purchase"
          color="info"
          variant="subtle"
          icon="i-lucide-clipboard-list"
          :title="`Recebendo o pedido ${purchase.code} de ${purchase.supplier.name}`"
          description="Vieram as quantidades que faltam chegar. Corrija pelo que chegou de verdade; produto que não veio, tire a linha."
          :actions="[{ label: 'Ver o pedido', to: `/app/purchases/${purchase.id}`, color: 'neutral', variant: 'outline' }]"
          data-testid="entry-purchase"
        />
        <UPageCard variant="subtle">
          <div class="grid grid-cols-6 gap-3">
            <UFormField label="Fornecedor" class="col-span-6 sm:col-span-4">
              <PartySelect v-model="form.supplierId" source="suppliers" :current="purchase ? purchase.supplier : null" placeholder="Buscar fornecedor" data-testid="entry-supplier" />
            </UFormField>
            <UFormField v-if="boxes.multi.value" label="Box que recebe" class="col-span-6 sm:col-span-2">
              <USelect v-model="unitId" :items="boxes.items()" class="w-full" data-testid="entry-unit" />
            </UFormField>
            <UFormField label="Data da entrada" class="col-span-6 sm:col-span-2">
              <UInput v-model="form.receivedOn" type="date" :max="today()" class="w-full" />
            </UFormField>
            <UFormField label="Modalidade" class="col-span-6 sm:col-span-2">
              <URadioGroup v-model="form.purchaseMode" orientation="horizontal" :items="Object.entries(purchaseModeLabels).map(([value, label]) => ({ value, label }))" />
            </UFormField>
            <UFormField v-if="form.purchaseMode === 'consignment'" label="Comissão (%)" class="col-span-3 sm:col-span-1">
              <UInputNumber v-model="form.commission" :step-snapping="false" :min="0" :max="100" :step="1" :format-options="{ maximumFractionDigits: 2 }" class="w-full" aria-label="Comissão" />
            </UFormField>
            <UFormField label="Nota / romaneio" class="col-span-3 sm:col-span-2">
              <UInput v-model="form.documentNumber" class="w-full" />
            </UFormField>
            <div class="col-span-6 flex items-center gap-2 text-sm text-muted">
              Etiqueta deste dia: <StockWeekdayChip :weekday="weekday" size="md" />
              <span>(rolo {{ dayColor(weekday).name }})</span>
              <NuxtLink to="/app/settings/day-colors" class="text-primary underline-offset-2 hover:underline">mudar as cores</NuxtLink>
            </div>
          </div>
        </UPageCard>

        <UPageCard title="Produtos" description="Cada linha vira um lote, com a sua etiqueta." variant="subtle">
          <ul class="space-y-3">
            <li v-for="(l, i) in lines" :key="l.key" class="grid grid-cols-12 gap-2 rounded-xl border border-default bg-default p-3" data-testid="entry-line">
              <div class="col-span-12 lg:col-span-4">
                <ProductPicker :model-value="l.product" data-testid="entry-product" @update:model-value="pick(l, $event)" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <UInputNumber :model-value="l.quantity" :step-snapping="false" @update:model-value="setQuantity(l, $event)" :min="0" :step="1" :format-options="{ maximumFractionDigits: 3 }" :placeholder="unit(l) ? `Qtd. (${unit(l)})` : 'Quantidade'" class="w-full" aria-label="Quantidade" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2" @focusin="selectEstimate(l, $event)">
                <UInputNumber :model-value="l.weightKg" :step-snapping="false" @update:model-value="setWeight(l, $event)" :min="0" :step="10" :format-options="{ maximumFractionDigits: 3 }" placeholder="Peso (kg)" class="w-full" aria-label="Peso total" />
              </div>
              <div v-if="form.purchaseMode === 'direct'" class="col-span-6 sm:col-span-3 lg:col-span-2">
                <MoneyInput v-model="l.unitCost" placeholder="Custo / un." class="w-full" aria-label="Custo por unidade" />
              </div>
              <div class="col-span-6 sm:col-span-3 lg:col-span-2">
                <USelect v-model="l.locationId" :items="locationItems" class="w-full" aria-label="Local" />
              </div>
              <div class="col-span-12 flex flex-wrap items-center gap-2">
                <UCheckbox v-model="l.hold" label="Chega em avaliação (fora da venda até liberar)" data-testid="entry-hold" />
                <UInput v-if="l.hold" v-model="l.holdReason" placeholder="Motivo (ex.: conferir maturação)" maxlength="300" class="min-w-0 flex-1" aria-label="Motivo da avaliação" data-testid="entry-hold-reason" />
              </div>
              <div class="col-span-12 flex items-center justify-between gap-2 text-sm text-muted">
                <span data-testid="entry-hint">
                  {{ [expiryHint(l), weightHint(l)].filter(Boolean).join(' · ') }}
                  <button v-if="!l.weightAuto && estimatedWeight(l) != null && estimatedWeight(l) !== l.weightKg" type="button" class="ml-1 text-primary underline-offset-2 hover:underline" @click="useEstimate(l)">
                    usar o peso médio ({{ kg(estimatedWeight(l)!) }} kg)
                  </button>
                </span>
                <UButton v-if="lines.length > 1" icon="i-lucide-trash-2" color="neutral" variant="ghost" size="sm" aria-label="Tirar" @click="lines.splice(i, 1)" />
              </div>
            </li>
          </ul>
          <UButton label="Adicionar produto" icon="i-lucide-plus" color="neutral" variant="outline" class="w-fit" data-testid="entry-add" @click="lines.push(newLine())" />
        </UPageCard>

        <UFormField label="Observações">
          <UInput v-model="form.notes" class="w-full" />
        </UFormField>
        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
        <div class="flex justify-end">
          <UButton type="submit" label="Registrar entrada" icon="i-lucide-check" size="lg" :loading="saving" />
        </div>
      </form>
    </template>
  </UDashboardPanel>
</template>
