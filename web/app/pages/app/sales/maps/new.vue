<script setup lang="ts">
import type { StoreOrder, StoreOrderPreview, CustomerStore } from '~/types'
import type { GridLine, GridStore } from '~/components/storeorders/MapGrid.vue'

definePageMeta({ layout: 'dashboard', permission: 'sales.edit' })
useHead({ title: 'Novo mapa · CEASA Fruit' })

// Novo mapa: escolha o cliente e importe a planilha (ou comece em branco),
// confira a grade (lojas novas, produtos sugeridos) e grave o rascunho.
// ?pedido=ID&anexo=AID: a planilha veio anexa a um pedido da caixa de entrada.
const route = useRoute()
const api = useApi()
const toast = useToast()
const boxes = useUnits()

const inboxId = Number(route.query.pedido) || null
const attachmentId = Number(route.query.anexo) || null
const tomorrow = () => { const d = new Date(); d.setDate(d.getDate() + 1); return d.toLocaleDateString('sv-SE') }
const form = reactive({
  customerId: null as number | null,
  customerName: '' as string,
  deliveryDate: tomorrow(),
  unitId: (boxes.current.value ?? undefined) as number | undefined,
  notes: '',
})
const sourceFile = ref<string | null>(null)
const stores = ref<GridStore[]>([])
const lines = ref<GridLine[]>([])
const warnings = ref<string[]>([])
const step = ref<'source' | 'grid'>('source')

// Veio da caixa de entrada: o cliente do pedido.
if (inboxId) {
  const { data } = await api.GET('/inbox/{id}', { params: { path: { id: inboxId } } })
  if (data?.customer) Object.assign(form, { customerId: data.customer.id, customerName: data.customer.name })
}

const file = ref<File | null>(null)
const fileInput = useTemplateRef<HTMLInputElement>('fileInput')
const reading = ref(false)
async function read() {
  if (!form.customerId) return void toast.add({ title: 'Escolha o cliente (a rede)', color: 'error' })
  if (!file.value && !(inboxId && attachmentId)) return void toast.add({ title: 'Escolha a planilha', color: 'error' })
  reading.value = true
  const chosen = file.value
  const customerId = form.customerId
  const { data, error } = await api.POST('/store-orders/import', {
    body: { customerId: String(customerId) },
    bodySerializer() {
      const fd = new FormData()
      fd.append('customerId', String(customerId))
      if (chosen) fd.append('file', chosen, chosen.name)
      else {
        fd.append('inboxOrderId', String(inboxId))
        fd.append('attachmentId', String(attachmentId))
      }
      return fd
    },
  })
  reading.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  const p = data as StoreOrderPreview
  const g = gridFromPreview(p)
  stores.value = g.stores
  lines.value = g.lines
  sourceFile.value = p.sourceFile
  warnings.value = p.warnings
  step.value = 'grid'
}

// Em branco: as lojas ativas do cliente, uma linha vazia.
async function blank() {
  if (!form.customerId) return void toast.add({ title: 'Escolha o cliente (a rede)', color: 'error' })
  const { data } = await api.GET('/customers/{id}/stores', { params: { path: { id: form.customerId } } })
  stores.value = ((data?.items ?? []) as CustomerStore[]).filter(s => s.active).map(s => ({ storeId: s.id, code: s.code, name: s.name }))
  lines.value = [{ key: 1, product: null, known: false, stockUnit: null, customerCode: '', customerDescription: '', factor: 1, unitPrice: null, quantities: stores.value.map(() => null) }]
  sourceFile.value = null
  warnings.value = []
  step.value = 'grid'
}

const unknownProducts = computed(() => lines.value.filter(l => !l.known).length)
const newStores = computed(() => stores.value.filter(s => !s.storeId).length)

const saving = ref(false)
async function save() {
  const r = gridToBody(stores.value, lines.value)
  if (r.error) return void toast.add({ title: r.error, color: 'error' })
  saving.value = true
  const { data, error } = await api.POST('/store-orders', {
    body: {
      ...r.body!, customerId: form.customerId!, deliveryDate: form.deliveryDate, unitId: form.unitId,
      notes: form.notes.trim() || undefined, sourceFile: sourceFile.value ?? undefined, inboxOrderId: inboxId ?? undefined,
    },
  })
  saving.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  dirty = false
  toast.add({ title: `Mapa ${(data as StoreOrder).id} gravado`, description: 'Lojas e códigos de produto ficaram guardados para o próximo mapa.', color: 'success' })
  await navigateTo(`/app/sales/maps/${(data as StoreOrder).id}`)
}
let dirty = true
useUnsavedChangesGuard(() => dirty && step.value === 'grid' && !saving.value)
</script>

<template>
  <UDashboardPanel id="store-order-new">
    <template #header>
      <AppNavbar title="Novo mapa">
        <template #right>
          <UButton v-if="step === 'grid'" label="Gravar rascunho" icon="i-lucide-check" :loading="saving" data-testid="map-save" @click="save" />
        </template>
      </AppNavbar>
    </template>
    <template #body>
      <div class="mx-auto w-full max-w-7xl space-y-4">
        <UPageCard variant="subtle">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-6">
            <UFormField label="Cliente (a rede)" required class="sm:col-span-3">
              <PartySelect v-model="form.customerId" source="customers" :current="form.customerId ? { id: form.customerId, name: form.customerName } : null" placeholder="Buscar cliente" data-testid="map-customer" />
            </UFormField>
            <UFormField label="Entrega" class="sm:col-span-1">
              <UInput v-model="form.deliveryDate" type="date" class="w-full" />
            </UFormField>
            <UFormField v-if="boxes.multi.value" label="Box que atende" class="sm:col-span-2">
              <USelect v-model="form.unitId" :items="boxes.items()" class="w-full" />
            </UFormField>
          </div>
        </UPageCard>

        <UPageCard v-if="step === 'source'" title="A planilha do cliente" description="O mapa no formato da rede: COD, descrição, embalagem, preço (CUSTOS), uma coluna por loja e TOTAL. Arquivos .xlsx ou .xlsm (a macro não é executada).">
          <div class="flex flex-wrap items-center gap-3">
            <template v-if="inboxId && attachmentId">
              <UBadge label="Planilha anexada ao pedido recebido" icon="i-lucide-paperclip" color="info" variant="subtle" />
            </template>
            <template v-else>
              <input ref="fileInput" type="file" accept=".xlsx,.xlsm" class="hidden" data-testid="map-file" @change="file = ($event.target as HTMLInputElement).files?.[0] ?? null">
              <UButton :label="file ? file.name : 'Escolher a planilha'" icon="i-lucide-file-spreadsheet" color="neutral" variant="outline" @click="fileInput?.click()" />
            </template>
            <UButton label="Ler a planilha" icon="i-lucide-scan-line" :loading="reading" data-testid="map-read" @click="read" />
            <UButton label="Começar em branco" color="neutral" variant="ghost" @click="blank" />
          </div>
        </UPageCard>

        <template v-else>
          <UAlert
            v-if="unknownProducts || newStores"
            color="info"
            variant="subtle"
            icon="i-lucide-sparkles"
            title="Confira antes de gravar"
            :description="[
              unknownProducts ? `${unknownProducts} produto(s) com código novo: o sistema sugeriu pelo nome; troque se estiver errado.` : '',
              newStores ? `${newStores} loja(s) nova(s): serão cadastradas no cliente.` : '',
              'Na próxima planilha, tudo isso já vem reconhecido.',
            ].filter(Boolean).join(' ')"
            data-testid="map-review"
          />
          <UAlert v-if="warnings.length" color="warning" variant="subtle" icon="i-lucide-triangle-alert" title="Partes da planilha não foram entendidas" :description="warnings.join(' · ')" />
          <StoreordersMapGrid v-model:stores="stores" v-model:lines="lines" :editable="true" />
          <UFormField label="Observações">
            <UTextarea v-model="form.notes" :rows="2" class="w-full" />
          </UFormField>
        </template>
      </div>
    </template>
  </UDashboardPanel>
</template>
