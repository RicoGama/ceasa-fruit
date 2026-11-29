<script setup lang="ts">
import type { CheckDetail, CompanyAccountOption } from '~/types'

// Detalhe de um cheque: os dados, o caminho (movimentações) e os botões do
// que pode acontecer agora (a API diz quais em `actions`).
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{
  checkId: number | null
  accounts: CompanyAccountOption[]
  canEdit: boolean
}>()
const emit = defineEmits<{ edit: [CheckDetail] }>()

const api = useApi()
const toast = useToast()

const check = ref<CheckDetail | null>(null)
async function load() {
  if (!props.checkId) return
  const { data } = await api.GET('/checks/{id}', { params: { path: { id: props.checkId } } })
  check.value = (data ?? null) as CheckDetail | null
}
watch(() => [open.value, props.checkId], () => { if (open.value) load() }, { immediate: true })
useRealtime('checks', (ev) => { if (open.value && ev.id === props.checkId) load() })

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const date = (s: string) => formatDate(`${s}T12:00:00`)

const statusColor: Record<string, 'neutral' | 'primary' | 'success' | 'warning' | 'error' | 'info'> = {
  in_hand: 'primary', deposited: 'info', cleared: 'success', returned: 'error',
  passed_on: 'warning', redeemed: 'neutral', cancelled: 'neutral', issued: 'primary',
}
const moveIcon: Record<string, string> = {
  register: 'i-lucide-file-plus', deposit: 'i-lucide-landmark', clear: 'i-lucide-circle-check',
  return: 'i-lucide-undo-2', pass_on: 'i-lucide-arrow-right-left', redeem: 'i-lucide-hand-coins', cancel: 'i-lucide-ban',
}

// --- Movimentação ------------------------------------------------------------------------
const action = ref<string | null>(null)
const move = reactive({
  occurredOn: '',
  companyAccountId: undefined as number | undefined,
  partyId: null as number | null,
  returnReason: undefined as string | undefined,
  notes: '',
})
const moving = ref(false)
const moveError = ref('')
const reasonItems = Object.entries(checkReturnReasonLabels).map(([value, label]) => ({ value, label }))
const accountItems = computed(() => props.accounts.map(a => ({ value: a.id, label: a.label })))

function startMove(kind: string) {
  action.value = kind
  Object.assign(move, {
    occurredOn: new Date().toLocaleDateString('sv-SE'),
    companyAccountId: check.value?.companyAccountId ?? (props.accounts.find(a => a.isDefault) ?? props.accounts[0])?.id,
    partyId: null, returnReason: undefined, notes: '',
  })
  moveError.value = ''
}

// Depositar antes do "bom para" é possível, mas o cliente pode reclamar.
const earlyDeposit = computed(() => action.value === 'deposit' && check.value && move.occurredOn < check.value.goodFor)

async function confirmMove() {
  const c = check.value
  if (!c || !action.value) return
  moving.value = true
  const { data, error } = await api.POST('/checks/{id}/movements', {
    params: { path: { id: c.id } },
    body: {
      kind: action.value as 'deposit',
      occurredOn: move.occurredOn,
      companyAccountId: action.value === 'deposit' ? move.companyAccountId : undefined,
      partyId: action.value === 'pass_on' ? move.partyId ?? undefined : undefined,
      returnReason: action.value === 'return' ? move.returnReason as '11' | undefined : undefined,
      notes: move.notes.trim() || undefined,
      version: c.version,
    },
  })
  moving.value = false
  if (error) {
    moveError.value = apiErrorMessage(error)
    return
  }
  toast.add({ title: `Cheque: ${checkMovementLabels[action.value as keyof typeof checkMovementLabels].toLowerCase()}`, color: 'success' })
  check.value = data as CheckDetail
  action.value = null
}
</script>

<template>
  <USlideover v-model:open="open" :title="check ? `Cheque nº ${check.number}` : 'Cheque'" :ui="{ content: 'sm:max-w-lg' }">
    <template #body>
      <div v-if="check" class="space-y-5" data-testid="check-detail">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="text-2xl font-bold text-highlighted">
              {{ money(check.amount) }}
            </p>
            <p class="text-sm text-muted">
              Bom para {{ date(check.goodFor) }} · emitido em {{ date(check.issueDate) }}
            </p>
          </div>
          <UBadge :label="checkStatusLabels[check.status]" :color="statusColor[check.status]" variant="subtle" size="lg" />
        </div>

        <dl class="grid grid-cols-2 gap-3 text-sm">
          <div class="col-span-2">
            <dt class="text-muted">
              Emitente
            </dt>
            <dd class="font-medium text-highlighted">
              {{ check.issuerName }}<span v-if="check.issuerDocument" class="text-muted"> · {{ formatDocument(check.issuerDocument) }}</span>
            </dd>
          </div>
          <div class="col-span-2">
            <dt class="text-muted">
              Banco / agência / conta
            </dt>
            <dd class="font-medium text-highlighted">
              {{ check.bank.code ?? '' }} {{ check.bank.shortName }} · ag. {{ check.branch }} · cc {{ check.account }}
            </dd>
          </div>
          <div v-if="check.party" class="col-span-2">
            <dt class="text-muted">
              {{ check.direction === 'received' ? 'Recebido de' : 'Pago a' }}
            </dt>
            <dd class="font-medium text-highlighted">
              {{ check.party.name }}
            </dd>
          </div>
          <div v-if="check.returnsCount">
            <dt class="text-muted">
              Devoluções
            </dt>
            <dd class="font-medium text-error">
              {{ check.returnsCount }}
            </dd>
          </div>
          <div v-if="check.notes" class="col-span-2">
            <dt class="text-muted">
              Observações
            </dt>
            <dd>{{ check.notes }}</dd>
          </div>
        </dl>

        <!-- Ações -->
        <div v-if="canEdit && (check.actions.length || check.editable)" class="flex flex-wrap gap-2">
          <UButton
            v-for="a in check.actions"
            :key="a"
            :label="checkActionLabels[a as keyof typeof checkActionLabels]"
            :color="a === 'return' || a === 'cancel' ? 'warning' : 'primary'"
            :variant="a === 'deposit' || a === 'clear' ? 'solid' : 'outline'"
            size="sm"
            @click="startMove(a)"
          />
          <UButton v-if="check.editable" label="Corrigir dados" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" @click="emit('edit', check)" />
        </div>

        <div v-if="action" class="space-y-3 rounded-xl border border-default p-3">
          <p class="font-medium text-highlighted">
            {{ checkActionLabels[action as keyof typeof checkActionLabels] }}
          </p>
          <div class="grid gap-3 sm:grid-cols-2">
            <UFormField label="Data">
              <UInput v-model="move.occurredOn" type="date" :max="new Date().toLocaleDateString('sv-SE')" class="w-full" />
            </UFormField>
            <UFormField v-if="action === 'deposit'" label="Conta da empresa">
              <USelect v-model="move.companyAccountId" :items="accountItems" placeholder="Escolha a conta" class="w-full" />
            </UFormField>
            <UFormField v-if="action === 'return'" label="Alínea" class="sm:col-span-2">
              <USelect v-model="move.returnReason" :items="reasonItems" placeholder="Motivo da devolução" class="w-full" />
            </UFormField>
            <UFormField v-if="action === 'pass_on'" label="Fornecedor" class="sm:col-span-2">
              <PartySelect v-model="move.partyId" source="suppliers" />
            </UFormField>
            <UFormField label="Observações" class="sm:col-span-2">
              <UInput v-model="move.notes" class="w-full" />
            </UFormField>
          </div>
          <UAlert v-if="earlyDeposit" color="warning" variant="subtle" icon="i-lucide-calendar-clock" title="Antes do “bom para”" description="Depositar antes da data combinada pode gerar reclamação do cliente." />
          <UAlert v-if="moveError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="moveError" />
          <div class="flex justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" size="sm" @click="action = null" />
            <UButton label="Confirmar" size="sm" icon="i-lucide-check" :loading="moving" @click="confirmMove" />
          </div>
        </div>

        <!-- Caminho do cheque -->
        <div>
          <p class="mb-2 text-sm font-medium text-highlighted">
            Caminho do cheque
          </p>
          <ol class="space-y-3 border-l border-default pl-4">
            <li v-for="m in check.movements" :key="m.id" class="relative">
              <UIcon :name="moveIcon[m.kind]" class="absolute -left-[1.6rem] top-0.5 size-4 rounded-full bg-default text-muted" />
              <p class="text-sm font-medium text-highlighted">
                {{ checkMovementLabels[m.kind] }} · {{ date(m.occurredOn) }}
              </p>
              <p class="text-xs text-muted">
                <template v-if="m.returnReason">
                  {{ checkReturnReasonLabels[m.returnReason as keyof typeof checkReturnReasonLabels] ?? m.returnReason }} ·
                </template>
                <template v-if="m.companyAccount">
                  {{ m.companyAccount }} ·
                </template>
                <template v-if="m.party">
                  {{ m.party.name }} ·
                </template>
                <template v-if="m.notes">
                  {{ m.notes }} ·
                </template>
                por {{ m.createdBy ?? 'Sistema' }}
              </p>
            </li>
          </ol>
        </div>
      </div>
    </template>
  </USlideover>
</template>
