<script setup lang="ts">
import type { StoreOrder } from '~/types'
import type { GridLine, GridStore } from '~/components/storeorders/MapGrid.vue'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })

// Um mapa: a grade (editável no rascunho), avisos (embalagem que não fecha,
// falta no estoque), confirmar = uma venda por loja; depois, as vendas e as
// impressões (separação geral e romaneio por loja).
const route = useRoute()
const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const id = Number(route.params.id)
useHead({ title: `Mapa ${id} · CEASA Fruit` })

const { data: order, refresh } = await useAsyncData(`store-order-${id}`, async () => {
  const { data, error } = await api.GET('/store-orders/{id}', { params: { path: { id } } })
  if (error) throw createError({ statusCode: error.status ?? 404, message: apiErrorMessage(error) })
  return data as StoreOrder
})
const stores = ref<GridStore[]>([])
const lines = ref<GridLine[]>([])
const changed = ref(false)
function fill() {
  if (!order.value) return
  const g = gridFromOrder(order.value)
  stores.value = g.stores
  lines.value = g.lines
  nextTick(() => { changed.value = false })
}
watch(order, fill, { immediate: true })
watch([stores, lines], () => { changed.value = true }, { deep: true })
useRealtime('store_orders', (ev) => { if (ev.id === id && !changed.value && !busy.value) refresh() })
useRealtime('sales', () => { if (order.value?.status === 'confirmed') refresh() })

const isDraft = computed(() => order.value?.status === 'draft')
const editable = computed(() => isDraft.value && auth.can('sales.edit'))
const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const day = (s: string) => formatDate(`${s}T12:00:00`)
const short = computed(() => (order.value?.lines ?? []).filter(l => l.available != null && Number(l.stockQuantity) > Number(l.available)))
const notMultiple = computed(() => (order.value?.lines ?? []).filter(l => l.notMultiple.length))

// --- Salvar alterações do rascunho ----------------------------------------------------------
const busy = ref(false)
const deliveryDate = ref('')
watch(order, o => { if (o) deliveryDate.value = o.deliveryDate }, { immediate: true })
async function save() {
  const o = order.value!
  const r = gridToBody(stores.value, lines.value)
  if (r.error) return void toast.add({ title: r.error, color: 'error' })
  busy.value = true
  const { data, error } = await api.PUT('/store-orders/{id}', {
    params: { path: { id } }, body: { ...r.body!, unitId: o.unitId, deliveryDate: deliveryDate.value, notes: o.notes ?? undefined, version: o.version },
  })
  busy.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: isStaleError(error) ? 'warning' : 'error' })
    if (isStaleError(error)) await refresh()
    return
  }
  order.value = data as StoreOrder
  toast.add({ title: 'Mapa salvo', color: 'success' })
}

// --- Confirmar -------------------------------------------------------------------------------
const confirmOpen = ref(false)
const confirmForm = reactive({ channel: 'auto' as 'auto' | 'phone' | 'whatsapp' | 'email' | 'salesperson', paymentTermId: null as number | null })
async function confirmMap() {
  const o = order.value!
  if (changed.value) return void toast.add({ title: 'Salve as alterações antes de confirmar', color: 'warning' })
  busy.value = true
  const { data, error } = await api.POST('/store-orders/{id}/confirm', {
    params: { path: { id } },
    body: { version: o.version, channel: confirmForm.channel === 'auto' ? undefined : confirmForm.channel, paymentTermId: confirmForm.paymentTermId ?? undefined },
  })
  busy.value = false
  if (error) return void toast.add({ title: 'Não foi possível confirmar', description: apiErrorMessage(error), color: 'error' })
  order.value = data as StoreOrder
  confirmOpen.value = false
  toast.add({ title: `Mapa confirmado: ${order.value.stores.length} vendas`, color: 'success' })
}

// --- Cancelar --------------------------------------------------------------------------------
const cancelOpen = ref(false)
const reason = ref('')
async function cancelMap() {
  if (!reason.value.trim()) return
  busy.value = true
  const { data, error } = await api.POST('/store-orders/{id}/cancel', { params: { path: { id } }, body: { reason: reason.value.trim(), version: order.value!.version } })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  order.value = data as StoreOrder
  cancelOpen.value = false
}
</script>

<template>
  <UDashboardPanel id="store-order">
    <template #header>
      <AppNavbar :title="order ? `Mapa ${order.id} · ${order.customerName}` : 'Mapa'">
        <template #right>
          <AuditHistoryButton v-if="order" entity-type="store_order" :entity-id="order.id" :title="`Mapa ${order.id}`" />
          <template v-if="editable">
            <UButton v-if="changed" label="Salvar" icon="i-lucide-save" color="neutral" variant="outline" :loading="busy" data-testid="map-update" @click="save" />
            <UButton label="Confirmar mapa" icon="i-lucide-check" :disabled="changed" data-testid="map-confirm" @click="confirmOpen = true" />
          </template>
        </template>
      </AppNavbar>
    </template>
    <template #body>
      <div v-if="order" class="mx-auto w-full max-w-7xl space-y-4">
        <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
          <UBadge :label="storeOrderStatusLabels[order.status]" :color="storeOrderStatusColors[order.status]" variant="subtle" size="lg" data-testid="map-status" />
          <span class="text-muted">Entrega</span>
          <UInput v-if="editable" v-model="deliveryDate" type="date" size="sm" class="w-40" @update:model-value="changed = true" />
          <span v-else class="font-medium text-highlighted">{{ day(order.deliveryDate) }}</span>
          <span class="text-muted">· {{ order.unitName }} · {{ order.stores.length }} lojas · {{ order.lines.length }} produtos</span>
          <span class="font-semibold text-highlighted">{{ money(order.total) }}</span>
          <NuxtLink v-if="order.inboxOrderId" :to="`/app/sales/inbox?pedido=${order.inboxOrderId}`" class="text-primary hover:underline">
            pedido recebido nº {{ order.inboxOrderId }}
          </NuxtLink>
          <span v-if="order.sourceFile" class="truncate text-muted">· {{ order.sourceFile }}</span>
        </div>

        <UAlert v-if="order.status === 'cancelled'" color="neutral" variant="subtle" icon="i-lucide-ban" :title="`Cancelado: ${order.cancelReason}`" />
        <UAlert
          v-if="order.status === 'confirmed'"
          color="success"
          variant="subtle"
          icon="i-lucide-check-circle"
          :title="`Confirmado${order.confirmedBy ? ' por ' + order.confirmedBy : ''}: uma venda por loja`"
          description="Cada venda segue a vida dela: separação, entrega e nota fiscal. Imprima a separação geral para tirar tudo da câmara de uma vez e o romaneio para conferir a carga de cada loja."
        >
          <template #actions>
            <UButton label="Separação geral" icon="i-lucide-printer" size="xs" color="success" variant="outline" :to="`/app/sales/maps/${order.id}/imprimir?tipo=separacao`" target="_blank" data-testid="map-print-picking" />
            <UButton label="Romaneio por loja" icon="i-lucide-printer" size="xs" color="success" variant="outline" :to="`/app/sales/maps/${order.id}/imprimir?tipo=romaneio`" target="_blank" />
          </template>
        </UAlert>
        <UAlert
          v-if="isDraft && short.length"
          color="error"
          variant="subtle"
          icon="i-lucide-package-x"
          :title="`Falta estoque para ${short.length} produto(s)`"
          :description="short.map(l => `${l.productName}: pede ${Number(l.stockQuantity).toLocaleString('pt-BR')}, tem ${Math.max(0, Number(l.available)).toLocaleString('pt-BR')}`).join(' · ')"
          data-testid="map-short"
        />
        <UAlert
          v-if="isDraft && notMultiple.length"
          color="warning"
          variant="subtle"
          icon="i-lucide-box"
          :title="`${notMultiple.length} produto(s) com quantidade que não fecha a embalagem`"
          description="As células em laranja não são múltiplas do fator (ex.: 110 kg em caixa de 20 kg). A venda sai com caixa fracionada; confirme com o cliente ou ajuste."
        />

        <StoreordersMapGrid v-model:stores="stores" v-model:lines="lines" :editable="editable" />

        <div v-if="editable" class="flex flex-wrap justify-between gap-2">
          <UButton label="Cancelar mapa" icon="i-lucide-ban" color="neutral" variant="ghost" @click="cancelOpen = true" />
          <UButton v-if="isDraft" label="Separação prévia" icon="i-lucide-printer" color="neutral" variant="ghost" :to="`/app/sales/maps/${order.id}/imprimir?tipo=separacao`" target="_blank" />
        </div>
      </div>

      <UModal v-model:open="confirmOpen" title="Confirmar o mapa" :description="order ? `Sai uma venda para cada uma das ${order.stores.length} lojas, com entrega em ${day(order.deliveryDate)}. Lojas com cadastro próprio saem no nome delas.` : ''">
        <template #body>
          <div class="space-y-4">
            <UFormField label="Condição de pagamento" help="Vazio = a de cada cliente">
              <PaymentTermSelect v-model="confirmForm.paymentTermId" />
            </UFormField>
            <UFormField label="Canal" help="Vazio = e-mail se veio da caixa de pedidos; senão telefone">
              <USelect
                v-model="confirmForm.channel"
                :items="[{ value: 'auto', label: 'Automático' }, { value: 'email', label: 'E-mail' }, { value: 'phone', label: 'Telefone' }, { value: 'whatsapp', label: 'WhatsApp' }, { value: 'salesperson', label: 'Vendedor externo' }]"
                class="w-full"
              />
            </UFormField>
            <UAlert v-if="short.length" color="warning" variant="subtle" icon="i-lucide-package-x" title="Há produto com falta no estoque" description="As vendas saem assim mesmo; o que faltar aparece na separação." />
          </div>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="confirmOpen = false" />
            <UButton :label="`Gerar ${order?.stores.length ?? ''} vendas`" icon="i-lucide-check" :loading="busy" data-testid="map-confirm-go" @click="confirmMap" />
          </div>
        </template>
      </UModal>

      <UModal v-model:open="cancelOpen" title="Cancelar o mapa">
        <template #body>
          <UInput v-model="reason" placeholder="Motivo (ex.: mapa repetido)" class="w-full" />
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="cancelOpen = false" />
            <UButton label="Cancelar mapa" color="error" :disabled="!reason.trim()" :loading="busy" @click="cancelMap" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
