<script setup lang="ts">
import type { Invoice } from '~/types'

// A nota fiscal de uma venda: o que falta para emitir (com o atalho para
// corrigir), os itens com CFOP e impostos e os totais. Transmitir põe a nota
// na fila da SEFAZ; a resposta chega em segundos (tempo real). Autorizada:
// baixar o XML, carta de correção (NF-e) e cancelar. Rejeitada: corrigir e
// refazer (o número continua o mesmo) ou inutilizar o número.
// Etapa 5d: DANFE em PDF (NF-e), cupom de 80 mm (NFC-e, sai sozinho ao
// autorizar), e-mail ao cliente e contingência quando a SEFAZ não responde.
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

// --- SEFAZ -------------------------------------------------------------------------------
const transmitting = ref(false)
async function transmit() {
  const inv = invoice.value
  if (!inv) return
  transmitting.value = true
  const { data, error } = await api.POST('/invoices/{id}/transmit', { params: { path: { id: inv.id } } })
  transmitting.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  invoice.value = data as Invoice
  emit('changed', data as Invoice)
  toast.add({ title: `Nota nº ${(data as Invoice).number} enviada à SEFAZ`, description: 'A resposta aparece aqui em alguns segundos.', color: 'info' })
}
// Enquanto está na SEFAZ, confere de tempos em tempos (além do tempo real).
let poll: ReturnType<typeof setInterval> | undefined
watch(() => [open.value, invoice.value?.status], () => {
  clearInterval(poll)
  if (open.value && invoice.value?.status === 'processing') poll = setInterval(load, 5000)
}, { immediate: true })
onBeforeUnmount(() => clearInterval(poll))

async function downloadAuthorized() {
  const inv = invoice.value
  if (!inv) return
  const { data, error } = await api.GET('/invoices/{id}/xml', { params: { path: { id: inv.id } }, parseAs: 'text' })
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  const url = URL.createObjectURL(new Blob([String(data)], { type: 'application/xml' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `${inv.accessKey}-nfe.xml`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

// --- Impressão ---------------------------------------------------------------------------
// DANFE: o PDF abre numa aba (com as vias da configuração) para imprimir na A4.
function openDanfe() {
  const inv = invoice.value
  if (inv) window.open(`/api/invoices/${inv.id}/danfe?print=true`, '_blank')
}
// Cupom: a página do cupom num quadro escondido imprime sozinha na térmica.
const canPrintReceipt = computed(() => {
  const inv = invoice.value
  return !!inv && inv.model === 65 && (inv.status === 'authorized' || (inv.status === 'processing' && inv.emissionType === 9))
})
function printReceipt(auto = false) {
  const inv = invoice.value
  if (!inv) return
  const frame = document.createElement('iframe')
  frame.style.cssText = 'position:fixed;right:0;bottom:0;width:0;height:0;border:0;visibility:hidden'
  frame.src = `/app/fiscal/cupom/${inv.id}?${auto ? 'auto' : 'print'}=1`
  document.body.appendChild(frame)
  setTimeout(() => frame.remove(), 120_000)
}
// NFC-e acabou de ser autorizada com a tela aberta: o cupom sai sozinho (se
// a configuração mandar). A emitida em contingência já foi impressa.
watch(() => invoice.value?.status, (now, before) => {
  const inv = invoice.value
  if (inv && before === 'processing' && now === 'authorized' && inv.model === 65 && inv.emissionType === 1) printReceipt(true)
})

// --- E-mail ao cliente --------------------------------------------------------------------
const emailOpen = ref(false)
const emailTo = ref('')
const emailError = ref('')
const emailing = ref(false)
function startEmail() {
  emailTo.value = invoice.value?.recipient?.email ?? ''
  emailError.value = ''
  emailOpen.value = true
}
async function sendEmail() {
  const inv = invoice.value
  if (!inv) return
  emailing.value = true
  emailError.value = ''
  const { data, error } = await api.POST('/invoices/{id}/email', { params: { path: { id: inv.id } }, body: { to: emailTo.value.trim() || undefined } })
  emailing.value = false
  if (error) return void (emailError.value = apiErrorMessage(error))
  emailOpen.value = false
  toast.add({ title: `Nota enviada para ${data?.to}`, description: 'O e-mail sai em instantes, com o XML' + (inv.model === 55 ? ' e o DANFE.' : '.'), color: 'success' })
}

// Cancelar, carta de correção, inutilizar e contingência: uma janela com o texto.
type Action = 'cancel' | 'correction' | 'inutilize' | 'contingency'
const action = ref<Action | null>(null)
const actionText = ref('')
const actionError = ref('')
const acting = ref(false)
const actionTitles: Record<Action, { title: string, description: string, label: string, button: string }> = {
  cancel: { title: 'Cancelar a nota na SEFAZ', description: 'A nota deixa de valer. A NF-e pode ser cancelada em até 24 horas da autorização; a NFC-e, em até 30 minutos (depois disso a SEFAZ recusa).', label: 'Justificativa', button: 'Cancelar a nota' },
  correction: { title: 'Carta de correção', description: 'Corrige dados que não mudam o imposto nem quem compra ou vende (ex.: endereço de entrega, transportador, observações). Cada nova carta substitui a anterior.', label: 'Correção', button: 'Registrar a carta' },
  inutilize: { title: 'Inutilizar o número', description: 'A nota rejeitada não vai mais ser enviada: o número é inutilizado na SEFAZ para não ficar buraco na numeração.', label: 'Justificativa', button: 'Inutilizar' },
  contingency: { title: 'Emitir em contingência', description: 'Use quando a SEFAZ não responde e o cliente não pode esperar. A nota é assinada de novo (outra chave, o mesmo número).', label: 'Justificativa', button: 'Emitir em contingência' },
}
const contingencyHelp = computed(() => invoice.value?.model === 65
  ? 'NFC-e offline: o cupom sai agora com o aviso "emitida em contingência" e a nota vai sozinha para a SEFAZ quando ela voltar (prazo de 24 horas).'
  : 'NF-e na SVC-AN: a nota vai para a SEFAZ virtual de contingência, que só funciona quando a SEFAZ a ativa.')
function startAction(a: Action) {
  action.value = a
  actionText.value = a === 'contingency' ? 'SEFAZ sem resposta no momento da venda' : ''
  actionError.value = ''
}
async function confirmAction() {
  const inv = invoice.value
  const a = action.value
  if (!inv || !a) return
  const text = actionText.value.trim()
  if (text.length < 15) return void (actionError.value = 'Escreva pelo menos 15 caracteres')
  acting.value = true
  actionError.value = ''
  const id = { params: { path: { id: inv.id } } }
  const res = a === 'cancel'
    ? await api.POST('/invoices/{id}/cancel', { ...id, body: { reason: text } })
    : a === 'correction'
      ? await api.POST('/invoices/{id}/corrections', { ...id, body: { text } })
      : a === 'contingency'
        ? await api.POST('/invoices/{id}/contingency', { ...id, body: { reason: text } })
        : await api.POST('/fiscal/inutilizations', { body: { model: inv.model as 55, series: inv.series, first: inv.number!, last: inv.number!, reason: text } })
  acting.value = false
  if (res.error) return void (actionError.value = apiErrorMessage(res.error))
  action.value = null
  const titles: Record<Action, string> = {
    cancel: 'Nota cancelada na SEFAZ', correction: 'Carta de correção registrada', inutilize: `Número ${inv.number} inutilizado`,
    contingency: inv.model === 65 ? 'NFC-e emitida em contingência: imprimindo o cupom' : 'NF-e enviada à SVC-AN',
  }
  toast.add({ title: titles[a], color: 'success' })
  await load()
  if (invoice.value) emit('changed', invoice.value)
  if (a === 'contingency' && invoice.value?.model === 65) printReceipt()
}
const accessKey = (k: string) => k.replace(/(\d{4})(?=\d)/g, '$1 ')
const when = (s: string) => new Date(s).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })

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
        <UAlert
          v-else-if="invoice.status === 'draft'"
          color="success"
          variant="subtle"
          icon="i-lucide-circle-check"
          title="Pronta para emitir"
          :description="invoice.number ? `Vai com o número ${invoice.number}, o mesmo da tentativa rejeitada.` : 'O número é dado na hora de transmitir.'"
          data-testid="invoice-ready"
        />

        <!-- Na SEFAZ / resposta -->
        <UAlert
          v-if="invoice.status === 'processing' && invoice.emissionType === 9"
          color="warning"
          variant="subtle"
          icon="i-lucide-wifi-off"
          title="Emitida em contingência (offline)"
          :description="`O cupom já vale. A nota vai sozinha para a SEFAZ quando ela voltar (prazo de 24 horas desde ${invoice.contingencyAt ? when(invoice.contingencyAt) : 'a emissão'}).${invoice.lastError ? ' ' + invoice.lastError : ''}`"
          data-testid="invoice-offline"
        />
        <UAlert v-else-if="invoice.status === 'processing'" :color="invoice.lastError ? 'warning' : 'info'" variant="subtle" icon="i-lucide-loader-circle" :ui="{ icon: 'animate-spin' }" title="Enviando à SEFAZ…" :description="invoice.lastError ?? 'A resposta aparece aqui em alguns segundos. Pode fechar a tela: a nota continua na fila.'" data-testid="invoice-processing" />
        <UAlert v-if="invoice.status === 'authorized' || invoice.status === 'cancelled'" :color="invoice.status === 'authorized' ? 'success' : 'neutral'" variant="subtle" :icon="invoice.status === 'authorized' ? 'i-lucide-badge-check' : 'i-lucide-ban'" :title="invoice.status === 'authorized' ? 'Autorizada pela SEFAZ' : `Cancelada: ${invoice.statusReason}`" data-testid="invoice-authorized">
          <template #description>
            <p>Protocolo {{ invoice.protocol }}<template v-if="invoice.authorizedAt"> · {{ when(invoice.authorizedAt) }}</template></p>
            <p v-if="invoice.emissionType !== 1">
              Emitida em contingência ({{ invoice.emissionType === 6 ? 'SVC-AN' : 'offline' }}): {{ invoice.contingencyReason }}
            </p>
            <p v-if="invoice.emailedTo" data-testid="invoice-emailed">
              Enviada por e-mail para {{ invoice.emailedTo }}<template v-if="invoice.emailedAt"> em {{ when(invoice.emailedAt) }}</template>
            </p>
            <p v-if="invoice.accessKey" class="mt-1 break-all font-mono text-xs">
              {{ accessKey(invoice.accessKey) }}
            </p>
          </template>
        </UAlert>
        <UAlert v-if="invoice.status === 'rejected'" color="error" variant="subtle" icon="i-lucide-circle-x" :title="`Rejeitada pela SEFAZ: ${invoice.statusReason}`" :description="`Corrija o que a SEFAZ apontou e refaça o rascunho: o número ${invoice.number} continua reservado para esta venda. Se a nota não vai mais sair, inutilize o número.`" data-testid="invoice-rejected" />
        <UAlert v-if="invoice.status === 'denied'" color="error" variant="subtle" icon="i-lucide-shield-x" :title="`Denegada: ${invoice.statusReason}`" description="A SEFAZ registrou a nota mas não autorizou o uso (irregularidade cadastral do emitente ou do destinatário). Fale com o contador." />
        <UAlert v-if="invoice.status === 'inutilized'" color="neutral" variant="subtle" icon="i-lucide-ban" :title="`Número ${invoice.number} inutilizado na SEFAZ`" />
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

        <div class="flex flex-wrap gap-2">
          <template v-if="auth.can('invoices.edit')">
            <UButton v-if="invoice.status === 'draft' && invoice.ready" label="Transmitir" icon="i-lucide-send" size="sm" :loading="transmitting" data-testid="invoice-transmit" @click="transmit" />
            <UButton v-if="invoice.status === 'draft' || invoice.status === 'rejected'" label="Refazer o rascunho" icon="i-lucide-refresh-cw" size="sm" color="neutral" variant="outline" :loading="redoing" data-testid="invoice-redo" @click="redo" />
            <UButton v-if="invoice.status === 'draft' && invoice.ready" label="XML de conferência" icon="i-lucide-file-code-2" size="sm" color="neutral" variant="outline" :loading="downloading" data-testid="invoice-xml" @click="downloadXml" />
            <UButton v-if="invoice.status === 'rejected'" label="Inutilizar o número" icon="i-lucide-ban" size="sm" color="neutral" variant="ghost" data-testid="invoice-inutilize" @click="startAction('inutilize')" />
            <UButton v-if="invoice.status === 'processing' && invoice.emissionType === 1 && invoice.lastError" label="Emitir em contingência" icon="i-lucide-wifi-off" size="sm" color="warning" data-testid="invoice-contingency" @click="startAction('contingency')" />
            <UButton v-if="invoice.status === 'authorized' || invoice.status === 'cancelled'" label="Enviar por e-mail" icon="i-lucide-mail" size="sm" color="neutral" variant="outline" data-testid="invoice-email" @click="startEmail" />
            <UButton v-if="invoice.status === 'authorized' && invoice.model === 55" label="Carta de correção" icon="i-lucide-file-pen" size="sm" color="neutral" variant="outline" data-testid="invoice-correction" @click="startAction('correction')" />
            <UButton v-if="invoice.status === 'authorized'" label="Cancelar a nota" icon="i-lucide-ban" size="sm" color="error" variant="ghost" data-testid="invoice-cancel" @click="startAction('cancel')" />
          </template>
          <UButton v-if="invoice.model === 55 && (invoice.status === 'authorized' || invoice.status === 'cancelled')" label="DANFE (PDF)" icon="i-lucide-printer" size="sm" data-testid="invoice-danfe" @click="openDanfe" />
          <UButton v-if="canPrintReceipt" label="Imprimir cupom" icon="i-lucide-printer" size="sm" data-testid="invoice-receipt" @click="printReceipt()" />
          <UButton v-if="['authorized', 'cancelled', 'denied'].includes(invoice.status)" label="Baixar XML" icon="i-lucide-download" size="sm" color="neutral" variant="outline" data-testid="invoice-download" @click="downloadAuthorized" />
          <AuditHistoryButton entity-type="invoice" :entity-id="invoice.id" :title="`Nota da venda nº ${invoice.saleNumber}`" />
        </div>

        <!-- Eventos -->
        <div v-if="invoice.events.length">
          <p class="mb-1 text-sm font-medium text-highlighted">
            Eventos na SEFAZ
          </p>
          <ul class="divide-y divide-default text-sm" data-testid="invoice-events">
            <li v-for="e in invoice.events" :key="e.id" class="py-1.5">
              <p>
                <span class="font-medium text-highlighted">{{ invoiceEventLabels[e.kind] }}<template v-if="e.kind === 'correction'"> nº {{ e.seq }}</template></span>
                <span class="text-muted"> · {{ when(e.createdAt) }} · protocolo {{ e.protocol }}<template v-if="e.createdBy"> · {{ e.createdBy }}</template></span>
              </p>
              <p class="text-xs text-muted">
                {{ e.text }}
              </p>
            </li>
          </ul>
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
      <UModal :open="!!action" :title="action ? actionTitles[action].title : ''" :description="action ? actionTitles[action].description : ''" @update:open="(v) => { if (!v) action = null }">
        <template #body>
          <UFormField v-if="action" :label="actionTitles[action].label" :help="`${actionText.trim().length} de no mínimo 15 caracteres`">
            <UTextarea v-model="actionText" :rows="3" :maxlength="action === 'correction' ? 1000 : 255" class="w-full" autofocus data-testid="invoice-action-text" />
          </UFormField>
          <p v-if="action === 'contingency'" class="mt-2 text-sm text-muted">
            {{ contingencyHelp }}
          </p>
          <UAlert v-if="actionError" class="mt-3" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="actionError" />
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="action = null" />
            <UButton v-if="action" :label="actionTitles[action].button" :color="action === 'cancel' ? 'error' : 'primary'" :loading="acting" data-testid="invoice-action-confirm" @click="confirmAction" />
          </div>
        </template>
      </UModal>
      <UModal v-model:open="emailOpen" title="Enviar a nota por e-mail" :description="invoice?.model === 55 ? 'Vão o XML e o DANFE em PDF.' : 'Vai o XML, com o endereço de consulta da NFC-e.'">
        <template #body>
          <UFormField label="E-mail" :help="invoice?.recipient?.email ? 'O do cadastro do cliente; pode trocar.' : 'O cliente não tem e-mail no cadastro.'">
            <UInput v-model="emailTo" type="email" class="w-full" autofocus data-testid="invoice-email-to" @keydown.enter="sendEmail" />
          </UFormField>
          <UAlert v-if="emailError" class="mt-3" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="emailError" />
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" @click="emailOpen = false" />
            <UButton label="Enviar" icon="i-lucide-send" :loading="emailing" data-testid="invoice-email-send" @click="sendEmail" />
          </div>
        </template>
      </UModal>
    </template>
  </USlideover>
</template>
