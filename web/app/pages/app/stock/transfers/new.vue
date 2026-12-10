<script setup lang="ts">
import type { PickedProduct } from '~/components/ProductPicker.vue'
import type { LotDetail } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock.edit' })
useHead({ title: 'Nova transferência · CEASA Fruit' })

// Mandar mercadoria para outro box (api/internal/stock/transfer.go). Cada
// linha é um produto (sai dos lotes que vencem primeiro) ou um lote lido na
// etiqueta. O saldo sai do box de origem ao enviar; o outro box confere na
// chegada e o lote novo lá mantém a cor do dia de entrada.

const api = useApi()
const toast = useToast()
const route = useRoute()
const boxes = useUnits()

const fromUnit = ref<number | undefined>(boxes.current.value ?? undefined)
const toUnit = ref<number | undefined>(undefined)
watch(boxes.current, (v) => { if (!fromUnit.value) fromUnit.value = v ?? undefined })
const toItems = computed(() => boxes.items().filter(i => i.value !== fromUnit.value))
// Com dois boxes, o destino é o outro.
watchEffect(() => {
  if (!toUnit.value || toUnit.value === fromUnit.value) toUnit.value = toItems.value.length === 1 ? toItems.value[0]!.value : undefined
})
const notes = ref('')

interface Line { key: number, product: PickedProduct | null, lot: LotDetail | null, quantity: number | null, available: number | null }
let nextKey = 1
const lines = ref<Line[]>([])
const newProductLine = (): Line => ({ key: nextKey++, product: null, lot: null, quantity: null, available: null })

const unitShort = (u?: string) => (u ? stockUnitShort[u as keyof typeof stockUnitShort] ?? u : '')
const qty = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 3 })

// Produto: mostra quanto tem no box de origem.
async function pickProduct(l: Line, p: PickedProduct | null) {
  l.product = p
  l.available = null
  if (!p || !fromUnit.value) return
  const { data } = await api.GET('/stock/products/{id}/availability', { params: { path: { id: p.id }, query: { unitId: fromUnit.value } } })
  l.available = data ? Number(data.balance) : null
}
watch(fromUnit, () => {
  lines.value = lines.value.filter(l => !l.lot) // lote lido era do outro box
  for (const l of lines.value) pickProduct(l, l.product)
})

// Etiqueta lida: o lote inteiro por padrão.
const scan = ref('')
async function addLot(code: string) {
  const id = Number(code.trim().toUpperCase().replace(/^L/, ''))
  if (!id) return
  const { data, error } = await api.GET('/stock/lots/{id}', { params: { path: { id } } })
  if (error || !data) return void toast.add({ title: `Lote ${code} não encontrado`, color: 'error' })
  const lot = data as LotDetail
  if (lot.unit.id !== fromUnit.value) return void toast.add({ title: `O lote ${lot.code} está em ${lot.unit.name}`, color: 'warning' })
  if (!Number(lot.balance)) return void toast.add({ title: `O lote ${lot.code} está sem saldo`, color: 'warning' })
  if (lines.value.some(l => l.lot?.id === lot.id)) return void toast.add({ title: `O lote ${lot.code} já está na lista`, color: 'info' })
  lines.value.push({ key: nextKey++, product: null, lot, quantity: Number(lot.balance), available: Number(lot.balance) })
}
async function readLabel() {
  const code = scan.value
  scan.value = ''
  await addLot(code)
}
onMounted(async () => {
  const id = Number(route.query.lote)
  if (id) await addLot(`L${id}`)
  if (!lines.value.length) lines.value.push(newProductLine())
})

const saving = ref(false)
const error = ref('')
async function save() {
  error.value = ''
  if (!toUnit.value) return void (error.value = 'Escolha o box de destino')
  const filled = lines.value.filter(l => l.product || l.lot)
  if (!filled.length) return void (error.value = 'Adicione um produto ou leia a etiqueta de um lote')
  const bad = filled.find(l => !l.quantity || l.quantity <= 0)
  if (bad) return void (error.value = `Informe a quantidade de ${bad.lot ? bad.lot.code : bad.product!.displayName}`)
  const over = filled.find(l => l.available != null && l.quantity! > l.available)
  if (over) return void (error.value = `${over.lot ? `O lote ${over.lot.code}` : over.product!.displayName} tem só ${qty(over.available!)} neste box`)
  saving.value = true
  const { data, error: err } = await api.POST('/stock/transfers', {
    body: {
      fromUnitId: fromUnit.value,
      toUnitId: toUnit.value,
      notes: notes.value.trim() || undefined,
      lines: filled.map(l => l.lot
        ? { lotId: l.lot.id, quantity: String(l.quantity) }
        : { productId: l.product!.id, quantity: String(l.quantity) }),
    },
  })
  saving.value = false
  if (err) return void (error.value = apiErrorMessage(err))
  toast.add({ title: `Transferência ${data!.code} enviada`, description: `A mercadoria fica em trânsito até ${boxes.name(toUnit.value)} conferir.`, color: 'success' })
  await navigateTo(`/app/stock/transfers?t=${data!.id}`)
}
</script>

<template>
  <UDashboardPanel id="transfer-new">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-5">
        <UAlert
          v-if="!boxes.multi.value"
          color="info"
          variant="subtle"
          icon="i-lucide-info"
          title="Só há um box cadastrado"
          description="Cadastre o outro box em Administração → Boxes e locais de estoque para transferir mercadoria."
        />
        <UPageCard variant="subtle">
          <div class="grid gap-3 sm:grid-cols-[1fr_auto_1fr] sm:items-end">
            <UFormField label="Sai de">
              <USelect v-model="fromUnit" :items="boxes.items()" class="w-full" data-testid="transfer-from" />
            </UFormField>
            <UIcon name="i-lucide-arrow-right" class="hidden size-5 self-center text-muted sm:mt-6 sm:block" />
            <UFormField label="Vai para">
              <USelect v-model="toUnit" :items="toItems" placeholder="Escolha o box" class="w-full" data-testid="transfer-to" />
            </UFormField>
          </div>
        </UPageCard>

        <UPageCard title="O que vai" description="Pelo produto (sai dos lotes que vencem primeiro) ou lendo a etiqueta de cada pilha.">
          <form class="mb-3 flex flex-wrap gap-2" @submit.prevent="readLabel">
            <UInput v-model="scan" icon="i-lucide-scan-line" placeholder="Ler etiqueta (L123)" class="w-full sm:w-56" aria-label="Ler etiqueta" data-testid="transfer-scan" />
            <UButton label="Adicionar produto" icon="i-lucide-plus" color="neutral" variant="outline" @click="lines.push(newProductLine())" />
          </form>
          <ul class="space-y-2">
            <li v-for="(l, i) in lines" :key="l.key" class="grid grid-cols-12 items-end gap-2 rounded-xl border border-default bg-default p-3" data-testid="transfer-line">
              <div class="col-span-12 sm:col-span-7">
                <template v-if="l.lot">
                  <p class="text-xs text-muted">
                    Lote lido
                  </p>
                  <p class="flex flex-wrap items-center gap-2 font-medium text-highlighted">
                    {{ l.lot.code }} · {{ l.lot.product.name }}
                    <StockWeekdayChip :weekday="l.lot.weekday" />
                    <UBadge v-if="l.lot.line === 'select'" label="Select" color="primary" variant="solid" size="sm" />
                  </p>
                  <p class="text-xs text-muted">
                    {{ l.lot.location.name }} · tem {{ qty(Number(l.lot.balance)) }} {{ unitShort(l.lot.stockUnit) }}
                  </p>
                </template>
                <UFormField v-else label="Produto">
                  <ProductPicker :model-value="l.product" data-testid="transfer-product" @update:model-value="pickProduct(l, $event)" />
                  <template v-if="l.product && l.available != null" #help>
                    {{ l.available ? `Tem ${qty(l.available)} neste box` : 'Sem estoque neste box' }}
                  </template>
                </UFormField>
              </div>
              <UFormField label="Quantidade" class="col-span-8 sm:col-span-4">
                <UInputNumber v-model="l.quantity" :min="0" :step-snapping="false" :format-options="{ maximumFractionDigits: 3 }" class="w-full" data-testid="transfer-qty" />
              </UFormField>
              <div class="col-span-4 flex justify-end sm:col-span-1">
                <UButton icon="i-lucide-trash-2" color="neutral" variant="ghost" :aria-label="`Tirar a linha ${i + 1}`" @click="lines.splice(i, 1)" />
              </div>
            </li>
          </ul>
        </UPageCard>

        <UFormField label="Observações">
          <UTextarea v-model="notes" :rows="2" placeholder="Ex.: para a loja do pavilhão; motorista João" class="w-full" />
        </UFormField>
        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" data-testid="transfer-error" />
        <div class="flex justify-end gap-2">
          <UButton label="Cancelar" color="neutral" variant="ghost" to="/app/stock/transfers" />
          <UButton label="Enviar" icon="i-lucide-truck" :loading="saving" :disabled="!boxes.multi.value" data-testid="transfer-save" @click="save" />
        </div>
      </div>
    </template>
  </UDashboardPanel>
</template>
