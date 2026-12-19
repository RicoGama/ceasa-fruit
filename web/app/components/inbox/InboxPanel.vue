<script setup lang="ts">
import type { InboxOrder } from '~/types'
import type { components } from '~/types/api'

type Proposal = components['schemas']['Proposal']

// Um pedido recebido: o que o cliente mandou (texto e anexos, como chegou),
// quem está atendendo, e a linha do tempo até a entrega. Daqui se pega o
// pedido, lança a venda já ligada a ele, ou descarta com o motivo.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ orderId: number | null }>()

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('sales.edit'))
const o = ref<InboxOrder | null>(null)
const loading = ref(false)

async function load() {
  if (!props.orderId) return
  loading.value = true
  const { data } = await api.GET('/inbox/{id}', { params: { path: { id: props.orderId } } })
  loading.value = false
  o.value = (data ?? null) as InboxOrder | null
  await loadProposals()
}

// --- Propostas de preço ----------------------------------------------------------------------
const proposals = ref<Proposal[]>([])
async function loadProposals() {
  if (!props.orderId) return
  const { data } = await api.GET('/inbox/{id}/proposals', { params: { path: { id: props.orderId } } })
  proposals.value = (data?.items ?? []) as Proposal[]
}
const current = computed(() => proposals.value[0] ?? null)
const accepted = computed(() => proposals.value.find(p => p.status === 'accepted') ?? null)
const showOld = ref(false)
const proposalOpen = ref(false)
async function onSent() {
  await load()
}
async function copyText(p: Proposal) {
  try {
    await navigator.clipboard.writeText(p.text)
    toast.add({ title: 'Texto copiado: é só colar no WhatsApp', color: 'success' })
  }
  catch {
    toast.add({ title: 'Não deu para copiar. Selecione o texto e copie.', color: 'warning' })
  }
}
async function acceptProposal(p: Proposal) {
  busy.value = true
  const { error } = await api.POST('/proposals/{id}/accept', { params: { path: { id: p.id } }, body: {} })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  toast.add({ title: 'Proposta aceita. Agora é lançar a venda.', color: 'success' })
  await load()
}
const loseOpen = ref(false)
const loseReason = ref<keyof typeof proposalLostReasonLabels>('price')
const loseNote = ref('')
const loseItems = Object.entries(proposalLostReasonLabels).map(([value, label]) => ({ value, label }))
async function loseProposal() {
  const p = current.value
  if (!p) return
  busy.value = true
  const { error } = await api.POST('/proposals/{id}/lose', { params: { path: { id: p.id } }, body: { reason: loseReason.value, note: loseNote.value.trim() || undefined } })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  loseOpen.value = false
  loseNote.value = ''
  toast.add({ title: 'Proposta registrada como perdida', color: 'neutral' })
  await load()
}
const dmy = (iso: string) => iso.slice(0, 10).split('-').reverse().join('/')
const brl = (v: string) => Number(v).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
watch(() => [open.value, props.orderId], () => { if (open.value) load() }, { immediate: true })
useRealtime('inbox', (ev) => { if (open.value && ev.id === props.orderId && !busy.value) load() })
useRealtime('sales', (ev) => { if (open.value && o.value?.saleId && ev.id === o.value.saleId) load() })

const isOpen = computed(() => o.value?.status === 'new' || o.value?.status === 'in_progress')
const mine = computed(() => !!o.value?.assignedTo && o.value.assignedTo === auth.user?.id)
// Pedido da área do cliente (decide-se no pedido do site). A solicitação do
// formulário público "Minha cotação" também é do site, mas segue como as outras.
const isSite = computed(() => o.value?.source === 'site' && !!o.value?.webOrderId)
const who = computed(() => {
  const x = o.value
  if (!x) return ''
  if (x.customer) return x.customer.name
  return x.senderName || x.senderEmail || x.senderPhone || 'Cliente não identificado'
})

// --- Ações -----------------------------------------------------------------------------------
const busy = ref(false)
type Action = 'claim' | 'release' | 'reopen'
const paths = {
  claim: '/inbox/{id}/claim',
  release: '/inbox/{id}/release',
  reopen: '/inbox/{id}/reopen',
} as const
async function act(a: Action, success: string) {
  const x = o.value
  if (!x) return
  busy.value = true
  const { data, error } = await api.POST(paths[a], { params: { path: { id: x.id } }, body: { version: x.version } })
  busy.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: isStaleError(error) ? 'warning' : 'error' })
    await load()
    return
  }
  o.value = data as InboxOrder
  toast.add({ title: success, color: 'success' })
}

// Cliente: quem é (o e-mail não estava no cadastro, ou o pedido veio por telefone).
const customerId = ref<number | null>(null)
watch(o, (x) => { customerId.value = x?.customer?.id ?? null })
async function saveCustomer(id: number | null) {
  const x = o.value
  if (!x || id === (x.customer?.id ?? null)) return
  busy.value = true
  const { data, error } = await api.POST('/inbox/{id}/customer', { params: { path: { id: x.id } }, body: { customerId: id, version: x.version } })
  busy.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    await load()
    return
  }
  o.value = data as InboxOrder
}
watch(customerId, id => saveCustomer(id))

// Anotação na linha do tempo ("liguei, confirmou", "cliente pediu para entregar às 6h").
const note = ref('')
async function addNote() {
  const x = o.value
  if (!x || !note.value.trim()) return
  busy.value = true
  const { data, error } = await api.POST('/inbox/{id}/notes', { params: { path: { id: x.id } }, body: { note: note.value.trim(), version: x.version } })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  o.value = data as InboxOrder
  note.value = ''
}

// Descartar, com o motivo.
const discardOpen = ref(false)
const reason = ref('')
const reasons = ['Não é pedido', 'Pedido repetido', 'Só cotação', 'Propaganda / spam']
async function discard() {
  const x = o.value
  if (!x || !reason.value.trim()) return
  busy.value = true
  const { data, error } = await api.POST('/inbox/{id}/discard', { params: { path: { id: x.id } }, body: { reason: reason.value.trim(), version: x.version } })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  o.value = data as InboxOrder
  discardOpen.value = false
  reason.value = ''
  toast.add({ title: 'Pedido descartado', color: 'success' })
}

// Planilha anexada (mapa de rede): importar como mapa de pedido por lojas.
const sheets = computed(() => (o.value?.attachments ?? []).filter(a => /\.xls[xm]$/i.test(a.filename)))
const attachmentUrl = (aid: number) => `/api/inbox/${o.value!.id}/attachments/${aid}`
const isImage = (ct: string) => ct.startsWith('image/')
const kb = (n: number) => n >= 1 << 20 ? `${(n / (1 << 20)).toLocaleString('pt-BR', { maximumFractionDigits: 1 })} MB` : `${Math.max(1, Math.round(n / 1024))} KB`
const timeline = computed(() => [...(o.value?.timeline ?? [])].reverse())
</script>

<template>
  <USlideover v-model:open="open" :title="o ? `Pedido recebido nº ${o.id}` : 'Pedido recebido'" :ui="{ content: 'sm:max-w-2xl' }">
    <template #body>
      <div v-if="o" class="space-y-5" data-testid="inbox-panel">
        <!-- Quem, como e quando -->
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0">
            <p class="flex items-center gap-2 text-lg font-semibold text-highlighted">
              <UIcon :name="inboxSourceIcons[o.source]" class="size-5 shrink-0 text-muted" />
              <span class="truncate">{{ who }}</span>
            </p>
            <p class="text-sm text-muted">
              {{ inboxSourceLabels[o.source] }} · {{ formatWhen(o.receivedAt) }}
              <template v-if="o.createdByName">
                · registrado por {{ o.createdByName }}
              </template>
            </p>
          </div>
          <UBadge :label="inboxStatusLabels[o.status]" :color="inboxStatusColors[o.status]" variant="subtle" data-testid="inbox-status" />
        </div>

        <!-- Situação e o que fazer -->
        <UAlert
          v-if="o.status === 'converted'"
          color="success"
          variant="subtle"
          icon="i-lucide-shopping-cart"
          :title="`Virou a venda nº ${o.saleNumber}`"
          :description="o.saleStatus ? `Situação da venda: ${saleStatusLabels[o.saleStatus]}` : undefined"
          :actions="[{ label: 'Abrir a venda', to: `/app/sales?venda=${o.saleId}`, color: 'success', variant: 'outline' }]"
        />
        <UAlert
          v-else-if="o.status === 'discarded'"
          color="neutral"
          variant="subtle"
          icon="i-lucide-archive-x"
          title="Descartado"
          :description="o.discardReason ?? undefined"
        />
        <UAlert
          v-else-if="isSite"
          color="info"
          variant="subtle"
          icon="i-lucide-globe"
          title="Pedido feito pelo cliente na área do cliente"
          description="Confirme ou recuse na tela de pedidos do site: o cliente recebe a resposta por e-mail."
          :actions="[{ label: 'Abrir o pedido do site', to: `/app/sales/web-orders?pedido=${o.webOrderId}`, color: 'info', variant: 'outline' }]"
        />
        <p v-else-if="o.status === 'in_progress'" class="flex items-center gap-2 text-sm" data-testid="inbox-assigned">
          <UIcon name="i-lucide-hand" class="size-4 text-info" />
          <span><strong class="text-highlighted">{{ mine ? 'Você' : o.assignedName }}</strong> está atendendo</span>
        </p>

        <div v-if="canEdit && !isSite" class="flex flex-wrap gap-2">
          <template v-if="isOpen">
            <UButton
              v-if="!accepted"
              :label="current?.status === 'sent' ? 'Revisar a proposta' : 'Responder com preços'"
              icon="i-lucide-receipt-text"
              :color="current ? 'neutral' : 'primary'"
              :variant="current ? 'outline' : 'solid'"
              data-testid="inbox-propose"
              @click="proposalOpen = true"
            />
            <UButton
              label="Lançar venda"
              icon="i-lucide-shopping-cart"
              :color="current && !accepted ? 'neutral' : 'primary'"
              :variant="current && !accepted ? 'outline' : 'solid'"
              :to="`/app/sales/new?pedido=${o.id}`"
              data-testid="inbox-convert"
            />
            <UButton
              v-if="!mine"
              :label="o.assignedTo ? 'Assumir o pedido' : 'Pegar para mim'"
              icon="i-lucide-hand"
              color="neutral"
              variant="outline"
              :loading="busy"
              data-testid="inbox-claim"
              @click="act('claim', 'O pedido é seu')"
            />
            <UButton
              v-else
              label="Devolver para a fila"
              icon="i-lucide-undo-2"
              color="neutral"
              variant="outline"
              :loading="busy"
              @click="act('release', 'Pedido devolvido para a fila')"
            />
            <UButton label="Descartar" icon="i-lucide-archive-x" color="neutral" variant="ghost" data-testid="inbox-discard" @click="discardOpen = true" />
          </template>
          <UButton
            v-else-if="o.status === 'discarded' || o.saleStatus === 'cancelled'"
            label="Reabrir"
            icon="i-lucide-rotate-ccw"
            color="neutral"
            variant="outline"
            :loading="busy"
            data-testid="inbox-reopen"
            @click="act('reopen', 'Pedido reaberto')"
          />
        </div>

        <!-- Cliente -->
        <div class="space-y-2 rounded-xl border border-default p-4">
          <UFormField v-if="canEdit && !isSite && o.status !== 'converted'" label="Cliente" :help="o.customer ? undefined : 'Não achamos o cliente pelo e-mail ou telefone. Escolha no cadastro.'">
            <PartySelect v-model="customerId" source="customers" :current="o.customer ? { id: o.customer.id, name: o.customer.name } : null" placeholder="Buscar cliente" data-testid="inbox-customer" />
          </UFormField>
          <UButton
            v-if="canEdit && isOpen && !o.customer && auth.can('customers.edit') && (o.requester || o.senderName || o.senderEmail)"
            label="Cadastrar cliente com estes dados"
            icon="i-lucide-user-plus"
            size="xs"
            color="neutral"
            variant="outline"
            :to="`/app/customers/new?pedido=${o.id}`"
            data-testid="inbox-new-customer"
          />
          <p v-else class="text-sm">
            <span class="text-muted">Cliente: </span>
            <NuxtLink v-if="o.customer" :to="`/app/customers/${o.customer.id}`" class="font-medium text-highlighted hover:text-primary">
              {{ o.customer.name }}
            </NuxtLink>
            <span v-else class="text-muted">não identificado</span>
          </p>
          <dl v-if="o.senderName || o.senderEmail || o.senderPhone || o.forwardedBy" class="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
            <template v-if="o.senderName || o.senderEmail">
              <dt class="text-muted">
                Quem mandou
              </dt>
              <dd class="min-w-0 truncate text-highlighted">
                {{ [o.senderName, o.senderEmail].filter(Boolean).join(' · ') }}
              </dd>
            </template>
            <template v-if="o.senderPhone">
              <dt class="text-muted">
                Telefone
              </dt>
              <dd class="text-highlighted">
                {{ formatPhone(o.senderPhone) }}
              </dd>
            </template>
            <template v-if="o.forwardedBy">
              <dt class="text-muted">
                Encaminhado por
              </dt>
              <dd class="min-w-0 truncate text-highlighted">
                {{ o.forwardedBy }}
              </dd>
            </template>
          </dl>
        </div>

        <!-- O que o cliente mandou -->
        <section class="space-y-2">
          <h3 class="text-sm font-semibold text-highlighted">
            {{ o.subject || 'O pedido' }}
          </h3>
          <div v-if="o.body" class="max-h-96 overflow-y-auto whitespace-pre-wrap rounded-xl bg-elevated/50 p-4 text-sm text-default" data-testid="inbox-body">
            {{ o.body }}
          </div>
          <p v-else-if="!o.attachments?.length" class="text-sm text-muted">
            Sem texto.
          </p>
          <div v-if="o.attachments?.length" class="grid gap-2 sm:grid-cols-2" data-testid="inbox-attachments">
            <a
              v-for="a in o.attachments"
              :key="a.id"
              :href="attachmentUrl(a.id)"
              target="_blank"
              rel="noopener"
              class="group flex items-center gap-3 overflow-hidden rounded-xl border border-default p-2 hover:border-primary"
            >
              <img v-if="isImage(a.contentType)" :src="attachmentUrl(a.id)" :alt="a.filename" class="size-14 shrink-0 rounded-lg object-cover" loading="lazy">
              <span v-else class="flex size-14 shrink-0 items-center justify-center rounded-lg bg-elevated">
                <UIcon :name="a.contentType === 'application/pdf' ? 'i-lucide-file-text' : a.contentType.includes('sheet') || a.contentType.includes('excel') ? 'i-lucide-file-spreadsheet' : 'i-lucide-paperclip'" class="size-6 text-muted" />
              </span>
              <span class="min-w-0">
                <span class="block truncate text-sm font-medium text-highlighted group-hover:text-primary">{{ a.filename }}</span>
                <span class="text-xs text-muted">{{ kb(a.size) }}</span>
              </span>
            </a>
          </div>
        </section>

        <div v-if="canEdit && isOpen && !isSite && sheets.length" class="flex flex-wrap items-center gap-2 rounded-xl border border-info/40 bg-info/5 p-3 text-sm" data-testid="inbox-map">
          <UIcon name="i-lucide-grid-3x3" class="size-4 text-info" />
          <span class="min-w-0 flex-1">Planilha anexada: se for o mapa de uma rede (produto × loja), importe como mapa.</span>
          <UButton
            v-for="a in sheets"
            :key="a.id"
            :label="sheets.length > 1 ? `Importar ${a.filename}` : 'Importar como mapa'"
            icon="i-lucide-grid-3x3"
            size="xs"
            color="info"
            variant="outline"
            :to="`/app/sales/maps/new?pedido=${o.id}&anexo=${a.id}`"
          />
        </div>
        <UAlert
          v-if="o.storeOrderId"
          color="success"
          variant="subtle"
          icon="i-lucide-grid-3x3"
          :title="`Virou o mapa nº ${o.storeOrderId}`"
          :actions="[{ label: 'Abrir o mapa', to: `/app/sales/maps/${o.storeOrderId}`, color: 'success', variant: 'outline' }]"
        />

        <!-- Propostas de preço -->
        <section v-if="proposals.length" class="space-y-3" data-testid="inbox-proposals">
          <h3 class="text-sm font-semibold text-highlighted">
            Proposta de preços
          </h3>
          <template v-for="(p, i) in proposals" :key="p.id">
            <div v-if="i === 0 || showOld" class="rounded-xl border p-4" :class="i === 0 ? 'border-default' : 'border-dashed border-default opacity-75'">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <p class="font-semibold text-highlighted">
                  Proposta {{ p.inboxOrderId }}.{{ p.version }}
                  <span class="text-sm font-normal text-muted">· {{ formatWhen(p.createdAt) }}<template v-if="p.createdBy"> · {{ p.createdBy }}</template></span>
                </p>
                <UBadge
                  :label="p.expired ? 'Vencida' : proposalStatusLabels[p.status]"
                  :color="p.expired ? 'warning' : proposalStatusColors[p.status]"
                  variant="subtle"
                  data-testid="proposal-status"
                />
              </div>
              <ul class="mt-3 divide-y divide-default text-sm">
                <li v-for="(it, k) in p.items" :key="k" class="flex items-baseline justify-between gap-3 py-1.5">
                  <span class="min-w-0">
                    <span class="text-highlighted">{{ it.productName }}</span>
                    <UBadge v-if="it.line === 'select'" label="Select" color="warning" variant="subtle" size="sm" class="ml-1" />
                    <span class="block text-xs text-muted">{{ Number(it.quantity).toLocaleString('pt-BR') }} {{ it.unitLabel }} × {{ brl(it.unitPrice) }}</span>
                  </span>
                  <span class="shrink-0 tabular-nums text-highlighted">{{ brl(it.total) }}</span>
                </li>
              </ul>
              <div class="mt-2 flex flex-wrap items-baseline justify-between gap-2 border-t border-default pt-2 text-sm">
                <span class="text-muted">
                  {{ p.deliveryMode === 'delivery' ? 'Entrega' : 'Retirada' }}<template v-if="Number(p.freight)"> · frete {{ brl(p.freight) }}</template>
                  <template v-if="p.paymentTermName"> · {{ p.paymentTermName }}</template>
                  · válida até {{ dmy(p.validUntil) }}
                  <template v-if="p.emailedTo"> · e-mail para {{ p.emailedTo }}</template>
                </span>
                <strong class="tabular-nums text-highlighted">{{ brl(p.total) }}</strong>
              </div>
              <p v-if="p.notes" class="mt-2 whitespace-pre-wrap text-sm text-muted">
                {{ p.notes }}
              </p>
              <p v-if="p.status === 'lost'" class="mt-2 text-sm text-error">
                Perdida: {{ proposalLostReasonLabels[p.lostReason!] }}<template v-if="p.decisionNote"> · {{ p.decisionNote }}</template>
              </p>
              <p v-else-if="p.status === 'accepted'" class="mt-2 text-sm text-success">
                Aceita<template v-if="p.decidedBy"> · registrado por {{ p.decidedBy }}</template><template v-if="p.decisionNote"> · {{ p.decisionNote }}</template>
              </p>
              <div v-if="i === 0" class="mt-3 flex flex-wrap gap-2">
                <UButton label="Copiar para o WhatsApp" icon="i-lucide-copy" size="xs" color="neutral" variant="outline" data-testid="proposal-copy" @click="copyText(p)" />
                <template v-if="canEdit && isOpen && p.status === 'sent'">
                  <UButton label="Cliente aceitou" icon="i-lucide-handshake" size="xs" color="success" variant="outline" :loading="busy" data-testid="proposal-accept" @click="acceptProposal(p)" />
                  <UButton label="Não fechou" icon="i-lucide-thumbs-down" size="xs" color="error" variant="ghost" data-testid="proposal-lose" @click="loseOpen = true" />
                </template>
              </div>
            </div>
          </template>
          <UButton
            v-if="proposals.length > 1"
            :label="showOld ? 'Esconder as versões anteriores' : `Ver as versões anteriores (${proposals.length - 1})`"
            size="xs"
            color="neutral"
            variant="link"
            @click="showOld = !showOld"
          />
        </section>

        <!-- Linha do tempo -->
        <section class="space-y-3">
          <h3 class="text-sm font-semibold text-highlighted">
            Linha do tempo
          </h3>
          <form v-if="canEdit" class="flex gap-2" @submit.prevent="addNote">
            <UInput v-model="note" placeholder="Anotar (ex.: liguei, confirmou 5 cx)" class="min-w-0 flex-1" data-testid="inbox-note" />
            <UButton type="submit" label="Anotar" color="neutral" variant="outline" :disabled="!note.trim()" :loading="busy" />
          </form>
          <ol class="space-y-3" data-testid="inbox-timeline">
            <li v-for="(e, i) in timeline" :key="i" class="flex gap-3">
              <span class="flex size-8 shrink-0 items-center justify-center rounded-full bg-elevated">
                <UIcon :name="inboxTimelineIcons[e.kind]" class="size-4 text-muted" />
              </span>
              <div class="min-w-0 pt-1 text-sm">
                <p class="text-highlighted">
                  {{ e.kind === 'note' ? e.note : inboxTimelineLabels[e.kind] }}
                  <span v-if="e.kind === 'converted' && o.saleNumber" class="text-muted">(venda nº {{ o.saleNumber }})</span>
                </p>
                <p v-if="e.kind !== 'note' && e.note" class="text-muted">
                  {{ e.note }}
                </p>
                <p class="text-xs text-muted">
                  {{ formatWhen(e.at) }}<template v-if="e.user">
                    · {{ e.user }}
                  </template>
                </p>
              </div>
            </li>
          </ol>
        </section>
      </div>
      <div v-else-if="loading" class="space-y-3">
        <USkeleton class="h-8 w-2/3" />
        <USkeleton class="h-24 w-full" />
        <USkeleton class="h-40 w-full" />
      </div>
    </template>
  </USlideover>
  <InboxProposalForm v-if="o" v-model:open="proposalOpen" :inbox-id="o.id" :customer-id="o.customer?.id ?? null" :request="{ title: o.subject || `Pedido nº ${o.id} · ${who}`, body: o.body ?? null }" @sent="onSent" />
  <UModal v-model:open="loseOpen" title="A proposta não fechou" description="O pedido sai dos abertos, com o motivo (entra no painel do gestor).">
    <template #body>
      <div class="space-y-3">
        <UFormField label="Por quê?">
          <USelect v-model="loseReason" :items="loseItems" class="w-full" data-testid="proposal-lose-reason" />
        </UFormField>
        <UFormField label="Detalhe (opcional)">
          <UInput v-model="loseNote" class="w-full" placeholder="Ex.: achou 10% mais barato no box ao lado" />
        </UFormField>
      </div>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Voltar" color="neutral" variant="ghost" @click="loseOpen = false" />
        <UButton label="Registrar como perdida" color="error" :loading="busy" data-testid="proposal-lose-confirm" @click="loseProposal" />
      </div>
    </template>
  </UModal>

  <UModal v-model:open="discardOpen" title="Descartar o pedido" description="Ele sai da fila e fica registrado com o motivo. Dá para reabrir depois.">
    <template #body>
      <div class="space-y-3">
        <div class="flex flex-wrap gap-2">
          <UButton v-for="r in reasons" :key="r" :label="r" size="sm" :color="reason === r ? 'primary' : 'neutral'" :variant="reason === r ? 'solid' : 'outline'" @click="reason = r" />
        </div>
        <UInput v-model="reason" placeholder="Ou escreva o motivo" class="w-full" data-testid="inbox-discard-reason" />
      </div>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="discardOpen = false" />
        <UButton label="Descartar" color="error" :disabled="!reason.trim()" :loading="busy" data-testid="inbox-discard-confirm" @click="discard" />
      </div>
    </template>
  </UModal>
</template>
