<script setup lang="ts">
import type { StockLocation, StockTransfer } from '~/types'

// Uma transferência: o que foi, de onde, e a conferência na chegada. Em
// trânsito, quem está no box de destino confere item por item (quanto chegou
// e em que local fica); o que faltou fica registrado. Recebida: imprime as
// etiquetas dos lotes novos (mesma cor do dia da entrada original).
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ transferId: number | null }>()

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const t = ref<StockTransfer | null>(null)

async function load() {
  if (!props.transferId) return
  const { data } = await api.GET('/stock/transfers/{id}', { params: { path: { id: props.transferId } } })
  t.value = (data ?? null) as StockTransfer | null
  if (t.value) resetCheck()
}
watch(() => [open.value, props.transferId], () => { if (open.value) load() }, { immediate: true })
useRealtime('stock', (ev) => { if (open.value && ev.id === props.transferId && !receiving.value) load() })

// Locais do box de destino.
const { data: locations } = await useAsyncData('stock-locations-active', async () => {
  const { data } = await api.GET('/stock-locations')
  return (data?.items ?? []).filter(l => l.active) as StockLocation[]
})
const destLocations = computed(() => (locations.value ?? []).filter(l => l.unitId === t.value?.toUnit.id))
const destDefault = computed(() => destLocations.value.find(l => l.isDefault)?.id)

// --- Conferência ---------------------------------------------------------------------------
const check = ref<Record<number, { qty: number | null, locationId: number | undefined }>>({})
function resetCheck() {
  check.value = Object.fromEntries((t.value?.items ?? []).map(i => [i.id, { qty: Number(i.quantity), locationId: destDefault.value }]))
}
watch(destDefault, (d) => { for (const c of Object.values(check.value)) if (!c.locationId) c.locationId = d })
const receiveNotes = ref('')
const receiving = ref(false)
const receiveError = ref('')
const missingTotal = computed(() => (t.value?.items ?? []).reduce((s, i) => s + Math.max(0, Number(i.quantity) - (check.value[i.id]?.qty ?? 0)), 0))
async function receive() {
  const tr = t.value
  if (!tr) return
  receiveError.value = ''
  for (const i of tr.items) {
    const c = check.value[i.id]!
    if (c.qty == null || c.qty < 0 || c.qty > Number(i.quantity)) return void (receiveError.value = `${i.lotCode}: informe de 0 a ${qty(i.quantity)}`)
  }
  receiving.value = true
  const { data, error } = await api.POST('/stock/transfers/{id}/receive', {
    params: { path: { id: tr.id } },
    body: {
      version: tr.version,
      notes: receiveNotes.value.trim() || undefined,
      items: tr.items.map(i => ({ itemId: i.id, receivedQuantity: String(check.value[i.id]!.qty), locationId: check.value[i.id]!.locationId })),
    },
  })
  receiving.value = false
  if (error) return void (receiveError.value = apiErrorMessage(error))
  t.value = data as StockTransfer
  toast.add({ title: `${tr.code} recebida`, description: 'Imprima as etiquetas dos lotes novos.', color: 'success' })
}

// --- Cancelar ------------------------------------------------------------------------------
const cancelOpen = ref(false)
const cancelReason = ref('')
const cancelError = ref('')
async function cancel() {
  const tr = t.value
  if (!tr) return
  if (cancelReason.value.trim().length < 3) return void (cancelError.value = 'Diga o motivo')
  const { data, error } = await api.POST('/stock/transfers/{id}/cancel', { params: { path: { id: tr.id } }, body: { reason: cancelReason.value.trim(), version: tr.version } })
  if (error) return void (cancelError.value = apiErrorMessage(error))
  t.value = data as StockTransfer
  cancelOpen.value = false
  toast.add({ title: `${tr.code} cancelada`, description: 'A mercadoria voltou para os lotes de origem.', color: 'success' })
}

const labelsLink = computed(() => {
  const ids = (t.value?.items ?? []).map(i => i.destLotId).filter(Boolean)
  return ids.length ? `/app/stock/labels?lots=${ids.join(',')}` : null
})
const qty = (s: string | number) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const unitShort = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const when = (s: string) => new Date(s).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })
const destItems = computed(() => destLocations.value.map(l => ({ value: l.id, label: l.name })))
</script>

<template>
  <USlideover v-model:open="open" :title="t ? `Transferência ${t.code}` : 'Transferência'" :ui="{ content: 'sm:max-w-2xl' }">
    <template #body>
      <div v-if="t" class="space-y-5" data-testid="transfer-panel">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="flex flex-wrap items-center gap-2 text-lg font-semibold text-highlighted">
              {{ t.fromUnit.name }} <UIcon name="i-lucide-arrow-right" class="size-4 text-muted" /> {{ t.toUnit.name }}
            </p>
            <p class="text-sm text-muted">
              Enviada {{ when(t.createdAt) }}<template v-if="t.createdBy">
                por {{ t.createdBy }}
              </template>
            </p>
            <p v-if="t.notes" class="text-sm text-muted">
              {{ t.notes }}
            </p>
          </div>
          <UBadge :label="transferStatusLabels[t.status]" :color="transferStatusColors[t.status]" variant="subtle" size="lg" data-testid="transfer-status" />
        </div>

        <UAlert v-if="t.status === 'received'" color="success" variant="subtle" icon="i-lucide-badge-check" :title="`Recebida ${when(t.receivedAt!)}${t.receivedBy ? ` por ${t.receivedBy}` : ''}`" :description="t.receiveNotes ?? undefined" />
        <UAlert v-if="t.status === 'cancelled'" color="neutral" variant="subtle" icon="i-lucide-ban" :title="`Cancelada: ${t.cancelReason}`" description="A mercadoria voltou para os lotes de origem." />

        <ul class="divide-y divide-default" data-testid="transfer-items">
          <li v-for="i in t.items" :key="i.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
            <div class="flex w-24 shrink-0 flex-col gap-1">
              <span class="font-semibold text-highlighted">{{ i.lotCode }}</span>
              <StockWeekdayChip :weekday="i.weekday" />
            </div>
            <div class="min-w-0 flex-1">
              <p class="flex items-center gap-2 font-medium text-highlighted">
                {{ i.product.name }}
                <UBadge v-if="i.line === 'select'" label="Select" color="primary" variant="solid" size="sm" />
              </p>
              <p class="text-xs text-muted">
                Saiu de {{ i.fromLocation }} · {{ qty(i.quantity) }} {{ unitShort(i.stockUnit) }}
                <template v-if="i.destLotCode">
                  · chegou em {{ i.destLocation }} como <span class="font-medium text-highlighted">{{ i.destLotCode }}</span>
                </template>
              </p>
              <p v-if="i.missing && Number(i.missing)" class="text-xs font-medium text-error">
                Faltaram {{ qty(i.missing) }} {{ unitShort(i.stockUnit) }} na conferência
              </p>
            </div>
            <!-- Conferência -->
            <div v-if="t.status === 'in_transit' && auth.can('stock.edit')" class="grid w-full grid-cols-2 gap-2 sm:w-72">
              <UFormField label="Chegou">
                <UInputNumber v-model="check[i.id]!.qty" :min="0" :max="Number(i.quantity)" :step-snapping="false" :format-options="{ maximumFractionDigits: 3 }" class="w-full" data-testid="transfer-received" />
              </UFormField>
              <UFormField label="Fica em">
                <USelect v-model="check[i.id]!.locationId" :items="destItems" class="w-full" />
              </UFormField>
            </div>
            <span v-else class="w-24 text-right font-semibold text-highlighted">{{ qty(i.receivedQuantity ?? i.quantity) }} {{ unitShort(i.stockUnit) }}</span>
          </li>
        </ul>

        <template v-if="t.status === 'in_transit' && auth.can('stock.edit')">
          <UFormField label="Observação da conferência">
            <UInput v-model="receiveNotes" placeholder="Ex.: uma caixa amassada" class="w-full" />
          </UFormField>
          <UAlert v-if="missingTotal" color="warning" variant="subtle" icon="i-lucide-triangle-alert" :title="`Vai registrar ${qty(missingTotal)} a menos do que foi enviado`" />
          <UAlert v-if="receiveError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="receiveError" />
        </template>

        <div class="flex flex-wrap gap-2">
          <template v-if="t.status === 'in_transit' && auth.can('stock.edit')">
            <UButton :label="`Confirmar a chegada em ${t.toUnit.name}`" icon="i-lucide-package-check" :loading="receiving" data-testid="transfer-receive" @click="receive" />
            <UButton label="Cancelar a transferência" icon="i-lucide-undo-2" color="error" variant="ghost" data-testid="transfer-cancel" @click="cancelOpen = true; cancelReason = ''; cancelError = ''" />
          </template>
          <UButton v-if="labelsLink" label="Imprimir etiquetas" icon="i-lucide-printer" :to="labelsLink" target="_blank" data-testid="transfer-labels" />
          <AuditHistoryButton entity-type="stock_transfer" :entity-id="t.id" :title="`Transferência ${t.code}`" />
        </div>
      </div>

      <UModal v-model:open="cancelOpen" title="Cancelar a transferência" description="A mercadoria volta para os lotes de onde saiu, no box de origem.">
        <template #body>
          <UFormField label="Motivo">
            <UInput v-model="cancelReason" placeholder="Ex.: o caminhão não saiu" class="w-full" autofocus data-testid="transfer-cancel-reason" />
          </UFormField>
          <UAlert v-if="cancelError" class="mt-3" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="cancelError" />
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="cancelOpen = false" />
            <UButton label="Cancelar a transferência" color="error" data-testid="transfer-cancel-confirm" @click="cancel" />
          </div>
        </template>
      </UModal>
    </template>
  </USlideover>
</template>
