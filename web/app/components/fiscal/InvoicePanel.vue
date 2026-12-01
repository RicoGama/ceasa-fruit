<script setup lang="ts">
import type { Invoice } from '~/types'

// A nota fiscal de uma venda: o que falta para emitir (com o atalho para
// corrigir), os itens com CFOP e impostos e os totais. A transmissão à SEFAZ
// entra nas próximas partes da etapa 5.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ invoiceId: number | null }>()
const emit = defineEmits<{ changed: [Invoice] }>()

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const invoice = ref<Invoice | null>(null)
// Refazer o rascunho troca a nota por outra (novo id): o painel segue a nova.
const currentId = ref<number | null>(props.invoiceId)
async function load() {
  if (!currentId.value) return
  const { data } = await api.GET('/invoices/{id}', { params: { path: { id: currentId.value } } })
  if (data) invoice.value = data as Invoice
}
watch(() => [open.value, props.invoiceId], () => {
  currentId.value = props.invoiceId
  if (open.value) load()
}, { immediate: true })
// Durante o "refazer" o aviso do rascunho apagado chega antes da resposta: ignora.
const redoing = ref(false)

// XML de conferência: montado e assinado com o próximo número, sem tomar o
// número nem transmitir. Dá para validar no validador público da SEFAZ.
const downloading = ref(false)
async function downloadXml() {
  const inv = invoice.value
  if (!inv) return
  downloading.value = true
  const { data, error } = await api.GET('/invoices/{id}/xml-preview', { params: { path: { id: inv.id } }, parseAs: 'text' })
  downloading.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  const key = /Id="NFe(\d{44})"/.exec(String(data))?.[1] ?? String(inv.id)
  const url = URL.createObjectURL(new Blob([String(data)], { type: 'application/xml' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `conferencia-${key}.xml`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
  toast.add({ title: 'XML de conferência baixado', description: 'Assinado com o próximo número, sem valor até ser transmitido.', color: 'success' })
}
useRealtime('invoices', (ev) => { if (open.value && !redoing.value && ev.id === currentId.value) load() })

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const qty = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const errors = computed(() => (invoice.value?.issues ?? []).filter(i => i.severity === 'error'))
const warnings = computed(() => (invoice.value?.issues ?? []).filter(i => i.severity === 'warning'))

// Onde corrigir cada pendência.
function fixLink(where: string) {
  const [kind, id] = where.split(':')
  switch (kind) {
    case 'company': return '/app/settings/company'
    case 'certificate': return '/app/settings/certificate'
    case 'settings': return '/app/settings/fiscal'
    case 'customer': return invoice.value?.recipient ? `/app/customers/${invoice.value.recipient.partyId}` : undefined
    case 'product': return `/app/products/${id}`
    case 'tax_group': return `/app/settings/fiscal?grupo=${id}`
  }
  return undefined
}

async function redo() {
  const inv = invoice.value
  if (!inv) return
  redoing.value = true
  const { data, error } = await api.POST('/sales/{id}/invoice', { params: { path: { id: inv.saleId } }, body: { model: inv.model as 55 } })
  redoing.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  invoice.value = data as Invoice
  currentId.value = (data as Invoice).id
  emit('changed', data as Invoice)
  toast.add({ title: 'Rascunho refeito', color: 'success' })
}
</script>

<template>
  <USlideover v-model:open="open" :title="invoice ? `${invoiceModelLabels[invoice.model]} da venda nº ${invoice.saleNumber}` : 'Nota fiscal'" :ui="{ content: 'sm:max-w-2xl' }">
    <template #body>
      <div v-if="invoice" class="space-y-5" data-testid="invoice-panel">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="text-2xl font-bold text-highlighted">
              {{ money(invoice.total) }}
            </p>
            <p class="text-sm text-muted">
              {{ invoiceModelLabels[invoice.model] }} série {{ invoice.series }}{{ invoice.number ? ` nº ${invoice.number}` : '' }}
              · {{ fiscalDestinationLabels[invoice.destination] }} · {{ invoice.operationNature }}
            </p>
            <p class="text-sm text-muted">
              {{ invoice.recipient ? invoice.recipient.name : 'Consumidor (sem identificação)' }}<template v-if="invoice.recipient?.document">
                · {{ formatDocument(invoice.recipient.document) }}
              </template>
            </p>
          </div>
          <div class="flex flex-col items-end gap-1">
            <UBadge :label="invoiceStatusLabels[invoice.status]" :color="invoiceStatusColors[invoice.status]" variant="subtle" size="lg" />
            <UBadge v-if="invoice.environment === 'homologation'" label="Homologação" color="warning" variant="outline" size="sm" />
          </div>
        </div>

        <!-- O que falta -->
        <UAlert
          v-if="errors.length"
          color="error"
          variant="subtle"
          icon="i-lucide-circle-alert"
          :title="`${errors.length} ${errors.length === 1 ? 'pendência impede' : 'pendências impedem'} a emissão`"
          data-testid="invoice-errors"
        >
          <template #description>
            <ul class="mt-1 space-y-1">
              <li v-for="(i, n) in errors" :key="n">
                {{ i.message }}
                <NuxtLink v-if="fixLink(i.where)" :to="fixLink(i.where)" class="ml-1 font-medium underline underline-offset-2">corrigir</NuxtLink>
              </li>
            </ul>
          </template>
        </UAlert>
        <UAlert v-else-if="invoice.status === 'draft'" color="success" variant="subtle" icon="i-lucide-circle-check" title="Pronta para emitir" description="Baixe o XML de conferência para o contador ou para o validador da SEFAZ. A transmissão entra na próxima parte da etapa 5." data-testid="invoice-ready" />
        <UAlert v-if="warnings.length" color="warning" variant="subtle" icon="i-lucide-triangle-alert" title="Avisos">
          <template #description>
            <ul class="mt-1 space-y-1">
              <li v-for="(i, n) in warnings" :key="n">
                {{ i.message }}
                <NuxtLink v-if="fixLink(i.where)" :to="fixLink(i.where)" class="ml-1 font-medium underline underline-offset-2">ver</NuxtLink>
              </li>
            </ul>
          </template>
        </UAlert>

        <div v-if="invoice.status === 'draft' && auth.can('invoices.edit')" class="flex flex-wrap gap-2">
          <UButton label="Refazer o rascunho" icon="i-lucide-refresh-cw" size="sm" color="neutral" variant="outline" :loading="redoing" data-testid="invoice-redo" @click="redo" />
          <UButton v-if="invoice.ready" label="XML de conferência" icon="i-lucide-file-code-2" size="sm" color="neutral" variant="outline" :loading="downloading" data-testid="invoice-xml" @click="downloadXml" />
          <UButton label="Emitir" icon="i-lucide-send" size="sm" color="neutral" variant="soft" disabled title="Transmissão à SEFAZ: próxima parte da etapa 5" />
          <AuditHistoryButton entity-type="invoice" :entity-id="invoice.id" :title="`Nota da venda nº ${invoice.saleNumber}`" />
        </div>

        <!-- Itens -->
        <div class="overflow-x-auto">
          <table class="w-full min-w-[34rem] text-sm">
            <thead class="text-left text-xs text-muted">
              <tr>
                <th class="py-1 pr-2 font-medium">
                  Produto
                </th>
                <th class="px-2 py-1 font-medium">
                  NCM
                </th>
                <th class="px-2 py-1 font-medium">
                  CFOP
                </th>
                <th class="px-2 py-1 font-medium">
                  CST
                </th>
                <th class="px-2 py-1 text-right font-medium">
                  ICMS
                </th>
                <th class="py-1 pl-2 text-right font-medium">
                  Valor
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-default">
              <tr v-for="it in invoice.items" :key="it.position" data-testid="invoice-item">
                <td class="py-1.5 pr-2">
                  <p class="font-medium text-highlighted">
                    {{ it.description }}
                  </p>
                  <p class="text-xs text-muted">
                    {{ qty(it.quantity) }} {{ it.unit }} × {{ money(it.unitPrice) }}
                  </p>
                </td>
                <td class="px-2 py-1.5 font-mono text-xs">
                  {{ it.ncm ?? '—' }}
                </td>
                <td class="px-2 py-1.5 font-mono text-xs">
                  {{ it.cfop ?? '—' }}
                </td>
                <td class="px-2 py-1.5 font-mono text-xs">
                  {{ it.icmsCst ?? '—' }}
                </td>
                <td class="px-2 py-1.5 text-right text-xs">
                  {{ Number(it.icmsValue) ? `${money(it.icmsValue)} (${Number(it.icmsRate).toLocaleString('pt-BR')}%)` : 'isento' }}
                </td>
                <td class="py-1.5 pl-2 text-right font-medium text-highlighted">
                  {{ money(it.total) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <dl class="ml-auto grid max-w-xs grid-cols-2 gap-x-4 gap-y-1 text-sm">
          <dt class="text-muted">
            Produtos
          </dt>
          <dd class="text-right">
            {{ money(invoice.totalProducts) }}
          </dd>
          <template v-if="Number(invoice.totalDiscount)">
            <dt class="text-muted">
              Desconto
            </dt>
            <dd class="text-right">
              − {{ money(invoice.totalDiscount) }}
            </dd>
          </template>
          <dt class="text-muted">
            ICMS
          </dt>
          <dd class="text-right">
            {{ money(invoice.icmsValue) }}
          </dd>
          <dt class="text-muted">
            PIS / COFINS
          </dt>
          <dd class="text-right">
            {{ money(invoice.pisValue) }} / {{ money(invoice.cofinsValue) }}
          </dd>
          <dt class="font-bold text-highlighted">
            Total da nota
          </dt>
          <dd class="text-right font-bold text-highlighted">
            {{ money(invoice.total) }}
          </dd>
        </dl>
      </div>
    </template>
  </USlideover>
</template>
