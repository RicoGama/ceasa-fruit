<script setup lang="ts">
// Receber uma parcela (toda ou parte). Com cheque, o cheque é cadastrado na
// mesma hora, junto com o recebimento. Cartão (e Pix pela maquininha): escolhe
// a maquininha, débito/crédito e as parcelas; a prévia mostra a taxa, o
// líquido e quando o dinheiro cai (a taxa da hora fica gravada). Parcela
// vencida: multa e juros à parte (no boleto, já vêm calculados pela regra da
// empresa; o caixa pode mudar ou dispensar).
import type { CardAcquirer, LateChargeRules } from '~/types'
//   <FinanceReceiveDialog v-model:open="open" :installment="x" @received="..." />
export interface InstallmentToReceive {
  id: number
  saleNumber: number
  number: number
  installments: number
  remaining: string
  method: string // forma prevista na venda
  customerName?: string | null
  dueDate: string
}

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ installment: InstallmentToReceive | null }>()
const emit = defineEmits<{ received: [] }>()

const api = useApi()
const toast = useToast()
const auth = useAuthStore()
const fullAccess = computed(() => auth.can('receivables.edit'))

type Method = keyof typeof receiptMethodLabels
const today = () => new Date().toLocaleDateString('sv-SE')
const form = reactive({
  amount: null as number | null,
  lateFee: 0 as number | null,
  interest: 0 as number | null,
  chargesTouched: false,
  method: 'cash' as Method,
  receivedOn: today(),
  notes: '',
  // cheque
  bank: null as BankChoice | null,
  branch: '',
  account: '',
  number: '',
  checkAmount: null as number | null,
  goodFor: '',
  issuerName: '',
  issuerDocument: '',
  // maquininha
  acquirerId: undefined as number | undefined,
  cardKey: '', // "debit:1", "credit:3"
  pixOnMachine: false,
  authorization: '',
})
const saving = ref(false)
const error = ref('')

// A forma prevista na venda vira a sugerida ("fiado" → dinheiro).
const planned: Record<string, Method> = { cash: 'cash', pix: 'pix', card: 'card', check: 'check', boleto: 'boleto', credit: 'cash' }
watch(open, (o) => {
  if (!o || !props.installment) return
  const i = props.installment
  Object.assign(form, {
    amount: Number(i.remaining), lateFee: 0, interest: 0, chargesTouched: false, method: planned[i.method] ?? 'cash', receivedOn: today(), notes: '',
    bank: null, branch: '', account: '', number: '', checkAmount: Number(i.remaining), goodFor: '',
    issuerName: i.customerName ?? '', issuerDocument: '',
    acquirerId: acquirers.value.length === 1 ? acquirers.value[0]!.id : undefined, cardKey: '', pixOnMachine: false, authorization: '',
  })
  error.value = ''
  loadAcquirers()
  loadRules()
})

// --- Multa e juros (resposta 4.7 do box) -----------------------------------------------------
const rules = ref<LateChargeRules | null>(null)
async function loadRules() {
  if (rules.value) return
  const { data } = await api.GET('/late-charge-rules')
  rules.value = data ?? null
}
const daysLate = computed(() => {
  const i = props.installment
  if (!i) return 0
  const ms = new Date(`${form.receivedOn}T12:00:00`).getTime() - new Date(`${i.dueDate}T12:00:00`).getTime()
  return Math.max(0, Math.round(ms / 86400000))
})
// A mesma conta da API: multa = % do que paga a parcela; juros = valor fixo × dias.
watch(() => [daysLate.value, form.amount, rules.value, open.value], () => {
  if (form.chargesTouched) return
  const r = rules.value
  if (!daysLate.value || !r || props.installment?.method !== 'boleto') {
    form.lateFee = 0
    form.interest = 0
    return
  }
  form.lateFee = Math.round((form.amount ?? 0) * Number(r.lateFeePercent)) / 100
  form.interest = Math.round(Number(r.dailyInterest) * 100 * daysLate.value) / 100
})
const charges = computed(() => (form.lateFee ?? 0) + (form.interest ?? 0))
const total = computed(() => (form.amount ?? 0) + charges.value)

// --- Maquininha -------------------------------------------------------------------------------
const acquirers = ref<CardAcquirer[]>([])
async function loadAcquirers() {
  const { data } = await api.GET('/card-acquirers')
  acquirers.value = (data?.items ?? []) as CardAcquirer[]
  if (!form.acquirerId && acquirers.value.length === 1) form.acquirerId = acquirers.value[0]!.id
}
const usesMachine = computed(() => (form.method === 'card' && acquirers.value.length > 0) || (form.method === 'pix' && form.pixOnMachine))
const acquirer = computed(() => acquirers.value.find(a => a.id === form.acquirerId) ?? null)
const acquirerItems = computed(() => acquirers.value
  .filter(a => form.method !== 'pix' || a.rates.some(r => r.modality === 'pix'))
  .map(a => ({ value: a.id, label: a.name })))
const pixMachines = computed(() => acquirers.value.filter(a => a.rates.some(r => r.modality === 'pix')))
const cardKeyItems = computed(() => (acquirer.value?.rates ?? [])
  .filter(r => r.modality !== 'pix')
  .map(r => ({ value: `${r.modality}:${r.installments}`, label: r.modality === 'debit' ? 'Débito' : r.installments === 1 ? 'Crédito à vista' : `Crédito ${r.installments}x` })))
watch(cardKeyItems, (items) => {
  if (!items.some(i => i.value === form.cardKey)) form.cardKey = items[0]?.value ?? ''
})
const cardChoice = computed(() => {
  if (form.method === 'pix') return { modality: 'pix' as const, installments: 1 }
  const [m, n] = form.cardKey.split(':')
  return m ? { modality: m as 'debit' | 'credit', installments: Number(n) } : null
})

// Prévia: taxa, líquido e repasses (mesma conta que a API faz ao gravar).
const preview = ref<{ feePercent: string, fee: string, net: string, settlements: { number: number, date: string, amount: string }[] } | null>(null)
let previewSeq = 0
watch(() => [open.value, usesMachine.value, form.acquirerId, form.cardKey, form.method, total.value], async () => {
  preview.value = null
  const c = cardChoice.value
  if (!open.value || !usesMachine.value || !form.acquirerId || !c || !form.amount || form.amount <= 0) return
  const seq = ++previewSeq
  const { data } = await api.GET('/card-acquirers/{id}/simulate', {
    params: { path: { id: form.acquirerId }, query: { amount: total.value.toFixed(2), modality: c.modality, installments: c.installments } },
  })
  if (seq === previewSeq) preview.value = data ?? null
})
const shortDate = (s: string) => new Date(`${s}T12:00:00`).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' })
watch(total, (a) => { if (form.method === 'check') form.checkAmount = a })

const methodItems = Object.entries(receiptMethodLabels).map(([value, label]) => ({ value, label }))
const brl = (n: number | string) => Number(n).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

async function save() {
  const i = props.installment
  if (!i) return
  error.value = ''
  if (!form.amount || form.amount <= 0) return void (error.value = 'Informe o valor')
  if ((form.lateFee ?? 0) < 0 || (form.interest ?? 0) < 0) return void (error.value = 'Multa e juros não podem ser negativos')
  if (form.amount > Number(i.remaining)) return void (error.value = `Falta receber só ${brl(i.remaining)}`)
  if (form.method === 'check' && !form.bank) return void (error.value = 'Escolha o banco do cheque')
  if (usesMachine.value && (!form.acquirerId || !cardChoice.value)) return void (error.value = 'Escolha a maquininha e a modalidade')
  saving.value = true
  const t = (s: string) => (s.trim() ? s.trim() : undefined)
  const { error: err } = await api.POST('/receivables/{id}/receipts', {
    params: { path: { id: i.id } },
    body: {
      amount: form.amount.toFixed(2),
      lateFee: daysLate.value && form.lateFee ? form.lateFee.toFixed(2) : undefined,
      interest: daysLate.value && form.interest ? form.interest.toFixed(2) : undefined,
      method: form.method,
      receivedOn: fullAccess.value ? form.receivedOn : undefined,
      notes: t(form.notes),
      check: form.method === 'check'
        ? {
            ispb: form.bank!.ispb,
            branch: onlyDigits(form.branch),
            account: form.account.trim().toUpperCase().replace(/\s/g, ''),
            number: onlyDigits(form.number),
            amount: (form.checkAmount ?? total.value).toFixed(2),
            issueDate: today(),
            goodFor: t(form.goodFor),
            issuerName: form.issuerName.trim(),
            issuerDocument: t(form.issuerDocument),
          }
        : undefined,
      card: usesMachine.value && form.acquirerId && cardChoice.value
        ? { acquirerId: form.acquirerId, modality: cardChoice.value.modality, installments: cardChoice.value.installments, authorization: t(form.authorization) }
        : undefined,
    },
  })
  saving.value = false
  if (err) {
    error.value = apiErrorMessage(err)
    return
  }
  toast.add({ title: `Recebido ${brl(daysLate.value ? total.value : form.amount)} (${receiptMethodLabels[form.method].toLowerCase()})`, color: 'success' })
  open.value = false
  emit('received')
}
</script>

<template>
  <UModal
    v-model:open="open"
    :title="installment ? `Receber · venda nº ${installment.saleNumber}` : 'Receber'"
    :description="installment ? `${installment.installments > 1 ? `Parcela ${installment.number} de ${installment.installments}` : 'Parcela única'} · falta ${brl(installment.remaining)}` : undefined"
    :ui="{ content: 'sm:max-w-xl' }"
  >
    <template #body>
      <form id="receive-form" class="grid grid-cols-6 gap-3" data-testid="receive-form" @submit.prevent="save">
        <UFormField label="Valor" class="col-span-6 sm:col-span-2">
          <MoneyInput v-model="form.amount" class="w-full" aria-label="Valor recebido" />
        </UFormField>
        <UFormField label="Forma" class="col-span-6 sm:col-span-2">
          <USelect v-model="form.method" :items="methodItems" class="w-full" data-testid="receive-method" />
        </UFormField>
        <UFormField v-if="fullAccess" label="Data" class="col-span-6 sm:col-span-2">
          <UInput v-model="form.receivedOn" type="date" :max="today()" class="w-full" />
        </UFormField>

        <template v-if="daysLate">
          <p class="col-span-6 text-sm font-medium text-highlighted">
            Atraso de {{ daysLate }} {{ daysLate === 1 ? 'dia' : 'dias' }}
            <span v-if="installment?.method === 'boleto' && rules" class="font-normal text-muted">
              · boleto: multa de {{ Number(rules.lateFeePercent).toLocaleString('pt-BR') }}% e juros de {{ brl(rules.dailyInterest) }} por dia
            </span>
          </p>
          <UFormField label="Multa" help="Zero = dispensar" class="col-span-3 sm:col-span-2">
            <MoneyInput v-model="form.lateFee" class="w-full" aria-label="Multa" data-testid="receive-late-fee" @update:model-value="form.chargesTouched = true" />
          </UFormField>
          <UFormField label="Juros" class="col-span-3 sm:col-span-2">
            <MoneyInput v-model="form.interest" class="w-full" aria-label="Juros" data-testid="receive-interest" @update:model-value="form.chargesTouched = true" />
          </UFormField>
          <div class="col-span-6 flex flex-col justify-end sm:col-span-2">
            <p class="text-xs text-muted">
              Total a receber
            </p>
            <p class="text-lg font-semibold text-highlighted" data-testid="receive-total">
              {{ brl(total) }}
            </p>
          </div>
        </template>

        <template v-if="form.method === 'check'">
          <p class="col-span-6 text-sm font-medium text-highlighted">
            Cheque (cadastrado junto com o recebimento)
          </p>
          <UFormField label="Banco" class="col-span-6">
            <BankSelect v-model="form.bank" />
          </UFormField>
          <UFormField label="Agência" class="col-span-2">
            <UInput v-model="form.branch" inputmode="numeric" class="w-full" />
          </UFormField>
          <UFormField label="Conta" class="col-span-2">
            <UInput v-model="form.account" class="w-full" />
          </UFormField>
          <UFormField label="Nº do cheque" class="col-span-2">
            <UInput v-model="form.number" inputmode="numeric" class="w-full" />
          </UFormField>
          <UFormField label="Valor do cheque" help="Pode ser maior: o resto paga outras parcelas" class="col-span-6 sm:col-span-3">
            <MoneyInput v-model="form.checkAmount" class="w-full" aria-label="Valor do cheque" />
          </UFormField>
          <UFormField label="Bom para" help="Vazio = à vista" class="col-span-6 sm:col-span-3">
            <UInput v-model="form.goodFor" type="date" :min="today()" class="w-full" />
          </UFormField>
          <UFormField label="Emitente" class="col-span-6 sm:col-span-4">
            <UInput v-model="form.issuerName" class="w-full" />
          </UFormField>
          <UFormField label="CPF/CNPJ do emitente" class="col-span-6 sm:col-span-2">
            <UInput v-model="form.issuerDocument" class="w-full" @blur="form.issuerDocument = formatDocument(form.issuerDocument)" />
          </UFormField>
        </template>

        <template v-if="form.method === 'pix' && pixMachines.length">
          <UCheckbox v-model="form.pixOnMachine" label="Pix pela maquininha (tem taxa)" class="col-span-6" data-testid="receive-pix-machine" />
        </template>
        <template v-if="usesMachine">
          <UFormField label="Maquininha" class="col-span-6 sm:col-span-3">
            <USelect v-model="form.acquirerId" :items="acquirerItems" placeholder="Escolha" class="w-full" data-testid="receive-acquirer" />
          </UFormField>
          <UFormField v-if="form.method === 'card'" label="Modalidade" class="col-span-6 sm:col-span-3">
            <USelect v-model="form.cardKey" :items="cardKeyItems" :disabled="!acquirer" placeholder="Escolha" class="w-full" data-testid="receive-card-modality" />
          </UFormField>
          <UFormField label="NSU / autorização" help="Do comprovante (opcional)" class="col-span-6 sm:col-span-3">
            <UInput v-model="form.authorization" maxlength="40" class="w-full" />
          </UFormField>
          <div v-if="preview" class="col-span-6 rounded-lg bg-elevated px-3 py-2 text-sm" data-testid="receive-card-preview">
            <p>
              Taxa {{ Number(preview.feePercent).toLocaleString('pt-BR', { maximumFractionDigits: 4 }) }}%:
              <span class="font-medium text-error">− {{ brl(preview.fee) }}</span> ·
              líquido <span class="font-semibold text-highlighted">{{ brl(preview.net) }}</span>
            </p>
            <p class="text-xs text-muted">
              <template v-if="preview.settlements.length === 1">
                Cai em {{ shortDate(preview.settlements[0]!.date) }}
              </template>
              <template v-else>
                Cai em {{ preview.settlements.length }} parcelas de {{ brl(preview.settlements[0]!.amount) }}, a partir de {{ shortDate(preview.settlements[0]!.date) }}
              </template>
            </p>
          </div>
        </template>

        <UFormField label="Observações" class="col-span-6">
          <UInput v-model="form.notes" class="w-full" />
        </UFormField>
        <UAlert v-if="error" class="col-span-6" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      </form>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
        <UButton type="submit" form="receive-form" label="Receber" icon="i-lucide-hand-coins" :loading="saving" />
      </div>
    </template>
  </UModal>
</template>
