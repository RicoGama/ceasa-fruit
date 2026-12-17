<script setup lang="ts">
import type { components } from '~/types/api'

// Pedidos de acesso à área do cliente feitos no site. Nada é liberado
// sozinho: pode ser um concorrente querendo ver os preços. O sistema mostra
// o que o cadastro tem daquele CPF/CNPJ (cliente, só fornecedor ou novo) e se
// o e-mail confere com o do cliente; quem decide aprova (cria o cliente, se
// for novo, e o acesso, e manda o convite) ou recusa (aviso genérico).
definePageMeta({ layout: 'dashboard' })
useHead({ title: 'Pedidos de acesso · CEASA Fruit' })

type Signup = components['schemas']['Signup']
type CNPJData = components['schemas']['CNPJData']

const auth = useAuthStore()
const api = useApi()
const toast = useToast()
const canEdit = computed(() => auth.can('portal_signups.approve'))
const { load: reloadBadge } = usePortalSignupsPending()

const tab = ref<'pending' | 'approved' | 'rejected'>('pending')
const tabs = [
  { label: 'Para decidir', value: 'pending' },
  { label: 'Aprovados', value: 'approved' },
  { label: 'Recusados', value: 'rejected' },
]
const { data, refresh, status } = await useAsyncData('portal-signups', async () => {
  const { data } = await api.GET('/portal-signups', { params: { query: { status: tab.value } } })
  return data ?? { items: [], pending: 0 }
}, { watch: [tab] })
useLiveRefresh('customers', refresh)

const items = computed(() => data.value?.items ?? [])
const selectedId = ref<number | null>(null)
const selected = computed(() => items.value.find(s => s.id === selectedId.value) ?? null)
const open = computed({ get: () => !!selected.value, set: (v) => { if (!v) selectedId.value = null } })

const knownLabel = {
  customer: { text: 'Já é cliente', color: 'success', icon: 'i-lucide-user-check' },
  supplier: { text: 'Só fornecedor', color: 'info', icon: 'i-lucide-truck' },
  new: { text: 'CPF/CNPJ novo', color: 'warning', icon: 'i-lucide-user-plus' },
} as const

const whenText = (iso: string) => new Date(iso).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' })

// --- Consulta na Receita (CNPJ) -----------------------------------------------------------
const receita = ref<CNPJData | null>(null)
const receitaMsg = ref('')
const receitaLoading = ref(false)
watch(selectedId, () => {
  receita.value = null
  receitaMsg.value = ''
  approveType.value = 'retailer'
  rejectReason.value = ''
  notify.value = true
  mode.value = null
})
async function consultReceita() {
  const s = selected.value
  if (!s) return
  receitaLoading.value = true
  const { data: d, response } = await api.GET('/cnpj/{cnpj}', { params: { path: { cnpj: s.document } } })
  receitaLoading.value = false
  if (d) receita.value = d
  else receitaMsg.value = response.status === 404 ? 'CNPJ não encontrado na Receita.' : 'Não deu para consultar a Receita agora.'
}
const sameName = computed(() => {
  const s = selected.value
  const r = receita.value
  if (!s || !r) return null
  const norm = (x: string) => x.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase().replace(/[^a-z0-9]/g, '')
  return norm(r.legalName) === norm(s.legalName) || (!!r.tradeName && norm(r.tradeName) === norm(s.tradeName ?? s.legalName))
})

// --- Decidir ----------------------------------------------------------------------------
const mode = ref<'approve' | 'reject' | null>(null)
const approveType = ref<keyof typeof customerTypeLabels>('retailer')
const typeItems = Object.entries(customerTypeLabels).map(([value, label]) => ({ value, label }))
const rejectReason = ref('')
const notify = ref(true)
const busy = ref(false)

async function approve() {
  const s = selected.value
  if (!s) return
  busy.value = true
  const { data: d, error } = await api.POST('/portal-signups/{id}/approve', {
    params: { path: { id: s.id } },
    body: { version: s.version, customerType: approveType.value },
  })
  busy.value = false
  if (error) return void toast.add({ title: 'Não foi possível aprovar', description: apiErrorMessage(error), color: 'error' })
  toast.add({ title: 'Acesso liberado', description: `O convite foi para ${d!.email}.`, color: 'success' })
  selectedId.value = null
  await Promise.all([refresh(), reloadBadge()])
}

async function reject() {
  const s = selected.value
  if (!s || rejectReason.value.trim().length < 3) return
  busy.value = true
  const { error } = await api.POST('/portal-signups/{id}/reject', {
    params: { path: { id: s.id } },
    body: { version: s.version, reason: rejectReason.value.trim(), notify: notify.value },
  })
  busy.value = false
  if (error) return void toast.add({ title: 'Não foi possível recusar', description: apiErrorMessage(error), color: 'error' })
  toast.add({ title: 'Pedido recusado', color: 'neutral' })
  selectedId.value = null
  await Promise.all([refresh(), reloadBadge()])
}
</script>

<template>
  <UDashboardPanel id="access-requests">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div>
        <h1 class="text-2xl font-bold text-highlighted">
          Pedidos de acesso
        </h1>
        <p class="mt-1 max-w-2xl text-sm text-muted">
          Quem pediu acesso à área do cliente pelo site. O acesso mostra os preços de cada cliente, então nada é liberado sem alguém conferir:
          veja se o CPF/CNPJ já é cliente e se o e-mail confere. Na dúvida, ligue antes.
        </p>
      </div>

      <UTabs v-model="tab" :items="tabs" :content="false" class="w-full sm:w-auto" />

      <div v-if="status === 'pending' && !items.length" class="space-y-2">
        <USkeleton v-for="i in 3" :key="i" class="h-20 rounded-xl" />
      </div>
      <UEmpty
        v-else-if="!items.length"
        icon="i-lucide-user-check"
        :title="tab === 'pending' ? 'Nenhum pedido para decidir' : 'Nada por aqui'"
        :description="tab === 'pending' ? 'Quando alguém pedir acesso pelo site, aparece aqui.' : undefined"
      />
      <ul v-else class="divide-y divide-default overflow-hidden rounded-xl ring ring-default" data-testid="signups-list">
        <li v-for="s in items" :key="s.id">
          <button type="button" class="flex w-full items-center gap-3 bg-default px-4 py-3 text-left hover:bg-elevated/50" @click="selectedId = s.id">
            <UIcon :name="knownLabel[s.known].icon" class="size-5 shrink-0 text-muted" />
            <span class="min-w-0 flex-1">
              <span class="block truncate font-semibold text-highlighted">{{ s.tradeName || s.legalName }}</span>
              <span class="block truncate text-xs text-muted">{{ formatDocument(s.document) }} · {{ s.contactName }} · {{ s.email }}</span>
            </span>
            <span class="hidden shrink-0 flex-col items-end gap-1 sm:flex">
              <UBadge :label="knownLabel[s.known].text" :color="knownLabel[s.known].color" variant="subtle" size="sm" />
              <span class="text-xs text-muted">{{ whenText(s.requestedAt) }}</span>
            </span>
            <UIcon name="i-lucide-chevron-right" class="size-4 shrink-0 text-dimmed" />
          </button>
        </li>
      </ul>

      <USlideover v-model:open="open" :title="selected ? (selected.tradeName || selected.legalName) : ''" :description="selected ? `Pedido feito no site em ${whenText(selected.requestedAt)}` : ''">
        <template #body>
          <div v-if="selected" class="space-y-5" data-testid="signup-detail">
            <!-- O que o cadastro diz -->
            <UAlert
              v-if="selected.known === 'customer'"
              :color="selected.emailMatches ? 'success' : 'warning'"
              variant="subtle"
              :icon="selected.emailMatches ? 'i-lucide-user-check' : 'i-lucide-triangle-alert'"
              :title="`Este ${selected.personType === 'company' ? 'CNPJ' : 'CPF'} já é cliente: ${selected.customerName}`"
              :description="selected.emailMatches
                ? 'O e-mail do pedido é o do cadastro (ou de um contato) do cliente.'
                : 'O e-mail do pedido NÃO é o do cadastro do cliente. Pode ser um funcionário novo, ou alguém usando o CNPJ de um cliente. Confirme com o cliente antes de liberar.'"
              :actions="selected.customerId ? [{ label: 'Abrir o cliente', to: `/app/customers/${selected.customerId}`, color: 'neutral', variant: 'outline' }] : undefined"
            />
            <UAlert
              v-else-if="selected.known === 'supplier'"
              color="info"
              variant="subtle"
              icon="i-lucide-truck"
              title="Este CPF/CNPJ é de um fornecedor"
              description="Ao aprovar, o mesmo cadastro passa a ser cliente também."
            />
            <UAlert
              v-else
              color="warning"
              variant="subtle"
              icon="i-lucide-user-plus"
              title="CPF/CNPJ que não está no cadastro"
              description="Ao aprovar, o cliente é criado com estes dados. Confira se é mesmo um comprador (e não um concorrente) antes de liberar os preços."
            />
            <UAlert v-if="selected.emailTaken" color="error" variant="subtle" icon="i-lucide-circle-alert" title="Já existe um acesso com este e-mail" description="Não dá para aprovar: o e-mail já é login de outro acesso." />
            <p v-if="selected.sameDocument" class="text-sm text-warning">
              <UIcon name="i-lucide-copy" class="mr-1 inline size-4 align-text-bottom" />
              Este {{ selected.personType === 'company' ? 'CNPJ' : 'CPF' }} tem mais {{ selected.sameDocument }} pedido(s) de acesso.
            </p>

            <!-- Dados do pedido -->
            <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm">
              <dt class="text-muted">
                {{ selected.personType === 'company' ? 'CNPJ' : 'CPF' }}
              </dt>
              <dd class="text-highlighted">
                {{ formatDocument(selected.document) }}
              </dd>
              <dt class="text-muted">
                {{ selected.personType === 'company' ? 'Razão social' : 'Nome' }}
              </dt>
              <dd class="text-highlighted">
                {{ selected.legalName }}
              </dd>
              <template v-if="selected.tradeName">
                <dt class="text-muted">
                  Fantasia
                </dt>
                <dd class="text-highlighted">
                  {{ selected.tradeName }}
                </dd>
              </template>
              <dt class="text-muted">
                Quem pediu
              </dt>
              <dd class="text-highlighted">
                {{ selected.contactName }}
              </dd>
              <dt class="text-muted">
                E-mail
              </dt>
              <dd class="break-all text-highlighted">
                {{ selected.email }}
              </dd>
              <template v-if="selected.phone">
                <dt class="text-muted">
                  Telefone
                </dt>
                <dd class="text-highlighted">
                  {{ formatPhone(selected.phone) }}
                </dd>
              </template>
              <template v-if="selected.city">
                <dt class="text-muted">
                  Cidade
                </dt>
                <dd class="text-highlighted">
                  {{ selected.city }}
                </dd>
              </template>
              <template v-if="selected.businessType">
                <dt class="text-muted">
                  Negócio
                </dt>
                <dd class="text-highlighted">
                  {{ selected.businessType }}
                </dd>
              </template>
            </dl>
            <p v-if="selected.message" class="whitespace-pre-wrap rounded-lg bg-elevated/60 p-3 text-sm text-highlighted">
              {{ selected.message }}
            </p>

            <!-- Receita -->
            <div v-if="selected.personType === 'company'" class="rounded-xl border border-default p-3 text-sm">
              <div class="flex items-center justify-between gap-2">
                <span class="font-semibold text-highlighted">Dados na Receita</span>
                <UButton v-if="!receita" label="Consultar" icon="i-lucide-search" size="xs" color="neutral" variant="outline" :loading="receitaLoading" data-testid="signup-receita" @click="consultReceita" />
              </div>
              <p v-if="receitaMsg" class="mt-2 text-muted">
                {{ receitaMsg }}
              </p>
              <div v-if="receita" class="mt-2 space-y-1">
                <p class="text-highlighted">
                  {{ receita.legalName }}<span v-if="receita.tradeName" class="text-muted"> · {{ receita.tradeName }}</span>
                </p>
                <p class="text-muted">
                  Situação: {{ receita.status || '?' }}<template v-if="receita.address.city">
                    · {{ receita.address.city.name }}/{{ receita.address.city.state }}
                  </template><template v-if="receita.mainActivity">
                    · {{ receita.mainActivity }}
                  </template>
                </p>
                <p v-if="sameName === false" class="text-warning">
                  O nome informado no pedido é diferente do nome na Receita.
                </p>
              </div>
            </div>

            <!-- Decidido -->
            <UAlert
              v-if="selected.status !== 'pending'"
              :color="selected.status === 'approved' ? 'success' : 'neutral'"
              variant="subtle"
              :title="selected.status === 'approved' ? 'Aprovado' : 'Recusado'"
              :description="`${selected.decidedBy ?? ''}${selected.decidedAt ? ' em ' + whenText(selected.decidedAt) : ''}${selected.rejectReason ? ' · ' + selected.rejectReason : ''}`"
            />
          </div>
        </template>

        <template v-if="selected && selected.status === 'pending' && canEdit" #footer>
          <div class="w-full space-y-3">
            <div v-if="mode === 'approve'" class="space-y-3">
              <UFormField v-if="selected.known !== 'customer'" label="Tipo de cliente">
                <USelect v-model="approveType" :items="typeItems" class="w-full" />
              </UFormField>
              <p class="text-sm text-muted">
                {{ selected.known === 'customer' ? 'Cria o acesso para este cliente' : 'Cria o cliente e o acesso' }} e manda o convite para <strong>{{ selected.email }}</strong>.
                Endereço, tabela de preço e crédito se completam depois no cadastro.
              </p>
              <div class="flex gap-2">
                <UButton label="Aprovar e mandar o convite" icon="i-lucide-check" color="success" :loading="busy" data-testid="signup-approve-confirm" @click="approve" />
                <UButton label="Voltar" color="neutral" variant="ghost" @click="mode = null" />
              </div>
            </div>
            <div v-else-if="mode === 'reject'" class="space-y-3">
              <UFormField label="Motivo (fica só no sistema)" required>
                <UTextarea v-model="rejectReason" :rows="2" class="w-full" placeholder="Ex.: não é comprador; liguei e não conhecem" data-testid="signup-reject-reason" />
              </UFormField>
              <UCheckbox v-model="notify" label="Avisar por e-mail (aviso genérico, sem o motivo)" />
              <div class="flex gap-2">
                <UButton label="Recusar" icon="i-lucide-x" color="error" :disabled="rejectReason.trim().length < 3" :loading="busy" data-testid="signup-reject-confirm" @click="reject" />
                <UButton label="Voltar" color="neutral" variant="ghost" @click="mode = null" />
              </div>
            </div>
            <div v-else class="flex flex-wrap gap-2">
              <UButton label="Aprovar" icon="i-lucide-check" color="success" :disabled="selected.emailTaken" data-testid="signup-approve" @click="mode = 'approve'" />
              <UButton label="Recusar" icon="i-lucide-x" color="error" variant="outline" data-testid="signup-reject" @click="mode = 'reject'" />
            </div>
          </div>
        </template>
      </USlideover>
    </template>
  </UDashboardPanel>
</template>
