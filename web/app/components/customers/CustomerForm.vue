<script setup lang="ts">
import { z } from 'zod'
import type { FormSubmitEvent } from '@nuxt/ui'
import type { Customer, CustomerCredit, CustomerFields, PartyMatch } from '~/types'

// Tela completa de cadastro/edição de cliente (mesmo desenho do fornecedor).
// customer = null -> novo; preenchido -> edição.
//
// Ainda não tem limite de crédito, prazo, tabela de preço nem entrega: isso
// espera as respostas de vendas e financeiro (documento da reunião).
const props = defineProps<{ customer: Customer | null }>()

const api = useApi()
const toast = useToast()
const auth = useAuthStore()
const canEdit = computed(() => auth.can('customers.edit'))
const form = useTemplateRef('form')
const saving = ref(false)

// Abas (só no cliente já cadastrado), na URL (?aba=lojas): Cadastro, Lojas
// (rede com várias lojas) e Códigos de produto (como o cliente chama).
const route = useRoute()
const router = useRouter()
type Tab = 'cadastro' | 'lojas' | 'codigos'
const tab = computed<Tab>({
  get: () => (props.customer && (route.query.aba === 'lojas' || route.query.aba === 'codigos') ? route.query.aba as Tab : 'cadastro'),
  set: v => router.replace({ query: { ...route.query, aba: v === 'cadastro' ? undefined : v } }),
})
const storeCount = ref<number>()
const codeCount = ref<number>()
const tabs = computed(() => [
  { label: 'Cadastro', value: 'cadastro', icon: 'i-lucide-id-card' },
  { label: 'Lojas', value: 'lojas', icon: 'i-lucide-store', badge: storeCount.value || undefined },
  { label: 'Códigos de produto', value: 'codigos', icon: 'i-lucide-barcode', badge: codeCount.value || undefined },
])

// --- Estado do formulário ------------------------------------------------------
// Pessoa (comum a fornecedor e cliente: utils/party-form.ts) + campos de cliente.

function emptyState() {
  return {
    ...emptyPartyState(),
    customerType: 'retailer' as NonNullable<CustomerFields['customerType']>,
    ceasaPavilion: '',
    ceasaBox: '',
    status: 'active' as NonNullable<CustomerFields['status']>,
    blockedReason: '',
    defaultPaymentTermId: null as number | null,
    priceTableId: null as number | null,
    creditLimit: null as number | null,
  }
}
type State = ReturnType<typeof emptyState>

function fromCustomer(c: Customer): State {
  return {
    ...partyStateFrom(c),
    customerType: c.customerType,
    ceasaPavilion: c.ceasaPavilion ?? '',
    ceasaBox: c.ceasaBox ?? '',
    status: c.status,
    blockedReason: c.blockedReason ?? '',
    defaultPaymentTermId: c.defaultPaymentTerm?.id ?? null,
    priceTableId: c.priceTable?.id ?? null,
    creditLimit: c.creditLimit != null ? Number(c.creditLimit) : null,
  }
}

// Limite de crédito: só o financeiro ou o gerente mudam; a situação vem da API.
const canSetCredit = computed(() => auth.can('receivables.edit') || auth.can('credit.override'))
const credit = ref<CustomerCredit | null>(null)
async function loadCredit() {
  if (!props.customer) return
  const { data } = await api.GET('/customers/{id}/credit', { params: { path: { id: props.customer.id } } })
  credit.value = (data ?? null) as CustomerCredit | null
}
onMounted(loadCredit)
useRealtime('receivables', () => loadCredit())
const brl = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

const state = reactive<State>(props.customer ? fromCustomer(props.customer) : emptyState())
// Versão que esta tela leu: vai junto ao salvar (409 se alguém salvou no meio).
const version = ref(props.customer?.version ?? 0)
const savedSnapshot = ref(JSON.stringify(state))
const dirty = computed(() => JSON.stringify(state) !== savedSnapshot.value)

// ?pedido=ID: cadastro do cliente a partir de um pedido da caixa (quem pediu
// pelo site sem ser cliente). Os dados vêm preenchidos; ao salvar, o pedido
// fica com o cliente e a tela volta para ele.
const fromInbox = !props.customer && Number(route.query.pedido) ? Number(route.query.pedido) : null
if (fromInbox) {
  const { data: io } = await api.GET('/inbox/{id}', { params: { path: { id: fromInbox } } })
  if (io && !io.customer) {
    const rq = io.requester
    const company = rq?.company || ''
    const name = rq?.name || io.senderName || ''
    const email = rq?.email || io.senderEmail || ''
    const phone = rq?.phone || io.senderPhone || ''
    const businessTypes: Record<string, State['customerType']> = { 'Supermercado': 'supermarket', 'Hortifruti': 'retailer', 'Atacado / distribuidor': 'wholesaler', 'Restaurante / food service': 'restaurant' }
    Object.assign(state, {
      legalName: company || name,
      tradeName: company ? company : '',
      email,
      phone,
      customerType: businessTypes[rq?.businessType ?? ''] ?? 'retailer',
      contacts: name ? [{ name, role: 'Compras', phone, isWhatsapp: false, email }] : [],
      notes: [`Cadastro a partir do pedido recebido nº ${fromInbox}.`, rq?.city ? `Cidade informada: ${rq.city}.` : ''].filter(Boolean).join(' '),
    })
    savedSnapshot.value = JSON.stringify(emptyState())
  }
}

// Cliente novo em cima de uma pessoa que já existe (ex.: um fornecedor com o mesmo CNPJ).
const reusing = ref<PartyMatch | null>(null)
function useExisting(match: PartyMatch) {
  reusing.value = match
  Object.assign(state, partyStateFrom(match))
}

// --- Validação ------------------------------------------------------------------
const schema = partySchema.extend({
  customerType: z.string(),
  ceasaPavilion: textField(30),
  ceasaBox: textField(30),
  status: z.string(),
  blockedReason: textField(500),
  defaultPaymentTermId: z.number().nullable(),
  priceTableId: z.number().nullable(),
  creditLimit: z.number().min(0, 'O limite não pode ser negativo').nullable(),
}).superRefine((v, ctx) => {
  checkPartyRules(v, ctx)
  if (v.status === 'blocked' && !v.blockedReason.trim()) {
    ctx.addIssue({ code: 'custom', path: ['blockedReason'], message: 'Informe o motivo do bloqueio' })
  }
})

// --- Envio ----------------------------------------------------------------------
function toBody(v: State): CustomerFields {
  const t = blankToUndefined
  return {
    ...partyBody(v),
    customerType: v.customerType,
    ceasaPavilion: t(v.ceasaPavilion),
    ceasaBox: t(v.ceasaBox),
    status: v.status,
    blockedReason: v.status === 'blocked' ? t(v.blockedReason) : undefined,
    defaultPaymentTermId: v.defaultPaymentTermId ?? undefined,
    priceTableId: v.priceTableId ?? undefined,
    creditLimit: v.creditLimit == null ? undefined : v.creditLimit.toFixed(2),
  }
}

// Cliente novo: já dar acesso à área do cliente (o convite sai ao salvar).
const portalInvite = reactive({ enabled: false, name: '', email: '' })
// O e-mail do acesso acompanha o e-mail do cadastro, até a pessoa mudar à mão.
let lastEmail = ''
watch(() => state.email, (e) => {
  if (!portalInvite.email || portalInvite.email === lastEmail) portalInvite.email = e ?? ''
  lastEmail = e ?? ''
})

async function sendPortalInvite(customerId: number) {
  const { error } = await api.POST('/customers/{id}/portal-accounts', {
    params: { path: { id: customerId } },
    body: { name: portalInvite.name.trim() || state.tradeName || state.legalName, email: portalInvite.email.trim() },
  })
  if (error) {
    toast.add({ title: 'Cliente salvo, mas o convite da área do cliente não saiu', description: apiErrorSummary(error), color: 'warning', duration: 0 })
    return
  }
  toast.add({ title: 'Convite da área do cliente enviado', description: `${portalInvite.email.trim()} vai receber o link para criar a senha.`, color: 'success' })
}

async function onSubmit(_event: FormSubmitEvent<z.output<typeof schema>>) {
  if (!props.customer && portalInvite.enabled && !/^\S+@\S+\.\S+$/.test(portalInvite.email.trim())) {
    toast.add({ title: 'Informe o e-mail do acesso à área do cliente', color: 'error' })
    return
  }
  saving.value = true
  const body = toBody(state)
  const result = props.customer
    ? await api.PUT('/customers/{id}', { params: { path: { id: props.customer.id } }, body: { ...body, version: version.value } })
    : await api.POST('/customers', {
        body: reusing.value ? { ...body, partyId: reusing.value.id, partyVersion: reusing.value.version } : body,
      })
  saving.value = false

  if (result.error) {
    if (isStaleError(result.error)) {
      toast.add({
        title: apiErrorMessage(result.error),
        description: props.customer
          ? 'Recarregue para ver a versão atual. O que você mudou nesta tela será descartado.'
          : 'Alguém alterou o cadastro que você está aproveitando. Saia e comece de novo para ver a versão atual.',
        color: 'warning',
        duration: 0,
        actions: props.customer ? [{ label: 'Recarregar', color: 'warning', variant: 'outline', onClick: reload }] : undefined,
      })
      return
    }
    if (result.response.status === 409) {
      form.value?.setErrors([{ name: 'document', message: apiErrorMessage(result.error) }])
    }
    else {
      form.value?.setErrors(apiFieldErrors(result.error))
    }
    toast.add({ title: apiErrorMessage(result.error), color: 'error' })
    return
  }

  const saved = result.data
  version.value = saved.version
  Object.assign(state, fromCustomer(saved))
  savedSnapshot.value = JSON.stringify(state)
  toast.add({ title: props.customer ? 'Cliente atualizado' : 'Cliente cadastrado', color: 'success' })
  if (!props.customer && portalInvite.enabled) await sendPortalInvite(saved.id)
  if (!props.customer && fromInbox) {
    // O pedido fica com o cliente novo; volta para ele.
    const { data: io } = await api.GET('/inbox/{id}', { params: { path: { id: fromInbox } } })
    if (io && !io.customer) {
      await api.POST('/inbox/{id}/customer', { params: { path: { id: fromInbox } }, body: { customerId: saved.id, version: io.version } })
    }
    await navigateTo(`/app/sales/inbox?pedido=${fromInbox}`)
    return
  }
  if (!props.customer) await navigateTo(`/app/customers/${saved.id}`)
}

async function reload() {
  if (!props.customer) return
  savedSnapshot.value = JSON.stringify(state) // descarta: não pergunta de novo
  await refreshNuxtData(`customer-${props.customer.id}`)
}

// Tempo real: outra pessoa alterou este cadastro (pelo cliente ou pelo fornecedor).
const { remoteChange } = useLiveRecord({
  topic: 'customers',
  id: () => props.customer?.id,
  version: () => version.value,
  dirty: () => dirty.value,
  fetchVersion: async () => {
    if (!props.customer) return undefined
    const { data, response } = await api.GET('/customers/{id}', { params: { path: { id: props.customer.id } } })
    return response.status === 404 ? undefined : data?.version
  },
  reload,
})

useUnsavedChangesGuard(() => dirty.value && !saving.value)

const title = computed(() => props.customer ? displayName(props.customer) : 'Novo cliente')
const customerTypeOptions = toOptions(customerTypeLabels)
const statusOptions = toOptions(supplierStatusLabels)
</script>

<template>
  <UDashboardPanel id="customer-form">
    <template #header>
      <AppNavbar :title="props.customer ? title : undefined">
        <template #right>
          <AuditHistoryButton v-if="props.customer" entity-type="party" :entity-id="props.customer.id" :title="title" />
          <template v-if="canEdit && tab === 'cadastro'">
            <UBadge v-if="dirty" label="Não salvo" color="warning" variant="subtle" class="hidden sm:inline-flex" />
            <UButton label="Cancelar" color="neutral" variant="ghost" to="/app/customers" class="hidden sm:inline-flex" />
            <UButton type="submit" form="customer-form" label="Salvar" icon="i-lucide-check" :loading="saving" />
          </template>
          <UBadge v-else-if="!canEdit" label="Somente consulta" color="neutral" variant="subtle" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <UTabs
        v-if="props.customer"
        v-model="tab"
        :items="tabs"
        :content="false"
        variant="link"
        class="mx-auto w-full lg:max-w-4xl"
        data-testid="customer-tabs"
      />
      <UForm
        v-show="tab === 'cadastro'"
        id="customer-form"
        ref="form"
        :schema="schema"
        :state="state"
        :disabled="!canEdit"
        class="flex flex-col gap-6 w-full lg:max-w-4xl mx-auto"
        @submit="onSubmit"
      >
        <RemoteChangeAlert :kind="remoteChange" back-to="/app/customers" @reload="reload" />

        <PartyIdentity
          :state="state"
          role="customer"
          description="Quem é o cliente. Só o nome é obrigatório."
          document-help="Feirante e consumidor podem ficar sem CPF"
          :lookup="!props.customer && canEdit"
          :reusing="reusing"
          :shared-with="props.customer?.alsoSupplier ? { role: 'supplier', id: props.customer.id } : null"
          :editable="canEdit"
          @use-existing="useExisting"
        >
          <UFormField label="Tipo de cliente" name="customerType">
            <USelect v-model="state.customerType" :items="customerTypeOptions" class="w-full" />
          </UFormField>
          <UFormField label="Situação" name="status">
            <USelect v-model="state.status" :items="statusOptions" class="w-full" />
          </UFormField>
          <UFormField v-if="state.status === 'blocked'" label="Motivo do bloqueio" name="blockedReason" required class="sm:col-span-2">
            <UInput v-model="state.blockedReason" placeholder="Ex.: cheque devolvido" class="w-full" />
          </UFormField>
          <UFormField label="Condição de pagamento padrão" name="defaultPaymentTermId" help="Cada venda pode usar outra">
            <PaymentTermSelect v-model="state.defaultPaymentTermId" :current="customer?.defaultPaymentTerm" />
          </UFormField>
          <UFormField label="Tabela de preço" name="priceTableId" help="Para cliente com preço especial">
            <PriceTableSelect v-model="state.priceTableId" :current="customer?.priceTable" />
          </UFormField>
          <UFormField label="Limite de crédito" name="creditLimit" :help="canSetCredit ? 'Vazio = sem limite' : 'Só o financeiro ou o gerente mudam'">
            <MoneyInput
              v-model="state.creditLimit"
              :disabled="!canSetCredit"
              placeholder="Sem limite"
              class="w-full"
              data-testid="credit-limit"
            />
          </UFormField>
          <div v-if="credit" class="flex flex-wrap items-center gap-2 text-sm sm:col-span-2" data-testid="customer-credit">
            <span class="text-muted">Deve hoje:</span>
            <span class="font-medium text-highlighted">{{ brl(credit.openBalance) }}</span>
            <UBadge v-if="Number(credit.overdue)" :label="`${brl(credit.overdue)} vencido`" color="error" variant="subtle" />
            <template v-if="credit.available != null">
              <span class="text-muted">· disponível</span>
              <span class="font-medium" :class="Number(credit.available) < 0 ? 'text-error' : 'text-highlighted'">{{ brl(credit.available) }}</span>
            </template>
          </div>
          <div class="grid grid-cols-2 gap-4 sm:col-span-2 sm:w-1/2 sm:pr-2">
            <UFormField label="Pavilhão na CEASA" name="ceasaPavilion" help="Se ele tem box">
              <UInput v-model="state.ceasaPavilion" placeholder="Ex.: 21" class="w-full" />
            </UFormField>
            <UFormField label="Box" name="ceasaBox">
              <UInput v-model="state.ceasaBox" placeholder="Ex.: 14" class="w-full" />
            </UFormField>
          </div>
        </PartyIdentity>

        <PartySections
          :state="state"
          payment-description="Dados bancários do cliente, para devoluções e para conferir de quem veio um PIX."
          notes-placeholder="Horário que costuma comprar, preferências, quem pode retirar mercadoria..."
        />

        <UPageCard
          v-if="!props.customer && canEdit"
          title="Área do cliente"
          description="O cliente vê os preços do dia, as compras e cuida dos dados de contato. Recebe por e-mail o login e o link para criar a senha."
          variant="subtle"
          data-testid="new-customer-portal"
        >
          <USwitch v-model="portalInvite.enabled" label="Dar acesso à área do cliente ao salvar" data-testid="new-customer-portal-switch" />
          <div v-if="portalInvite.enabled" class="mt-3 grid gap-3 sm:grid-cols-2">
            <UFormField label="Nome de quem vai entrar" help="Vazio = nome do cliente">
              <UInput v-model="portalInvite.name" class="w-full" data-testid="new-customer-portal-name" />
            </UFormField>
            <UFormField label="E-mail (será o login)" required>
              <UInput v-model="portalInvite.email" type="email" class="w-full" data-testid="new-customer-portal-email" />
            </UFormField>
          </div>
        </UPageCard>

        <div v-if="canEdit" class="flex justify-end gap-2 pb-6">
          <UButton label="Cancelar" color="neutral" variant="ghost" to="/app/customers" />
          <UButton type="submit" label="Salvar cliente" icon="i-lucide-check" :loading="saving" />
        </div>
      </UForm>
      <CustomersCustomerStores
        v-if="props.customer"
        v-show="tab === 'lojas'"
        :customer-id="props.customer.id"
        :can-edit="canEdit"
        @count="storeCount = $event"
      />
      <CustomersCustomerProductCodes
        v-if="props.customer"
        v-show="tab === 'codigos'"
        :customer-id="props.customer.id"
        :can-edit="canEdit"
        @count="codeCount = $event"
      />
      <div v-if="props.customer" v-show="tab === 'cadastro'" class="mx-auto w-full pb-6 lg:max-w-4xl">
        <CustomersPortalAccess
          :customer-id="props.customer.id"
          :can-edit="auth.can('portal_signups.approve')"
          :suggested-email="props.customer.email"
          :suggested-name="props.customer.tradeName ?? props.customer.legalName"
        />
      </div>
    </template>
  </UDashboardPanel>
</template>
