<script setup lang="ts">
// Receber uma parcela (toda ou parte). Com cheque, o cheque é cadastrado na
// mesma hora, junto com o recebimento.
//   <FinanceReceiveDialog v-model:open="open" :installment="x" @received="..." />
export interface InstallmentToReceive {
  id: number
  saleNumber: number
  number: number
  installments: number
  remaining: string
  method: string // forma prevista na venda
  customerName?: string | null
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
})
const saving = ref(false)
const error = ref('')

// A forma prevista na venda vira a sugerida ("fiado" → dinheiro).
const planned: Record<string, Method> = { cash: 'cash', pix: 'pix', card: 'card', check: 'check', boleto: 'boleto', credit: 'cash' }
watch(open, (o) => {
  if (!o || !props.installment) return
  const i = props.installment
  Object.assign(form, {
    amount: Number(i.remaining), method: planned[i.method] ?? 'cash', receivedOn: today(), notes: '',
    bank: null, branch: '', account: '', number: '', checkAmount: Number(i.remaining), goodFor: '',
    issuerName: i.customerName ?? '', issuerDocument: '',
  })
  error.value = ''
})
watch(() => form.amount, (a) => { if (form.method === 'check') form.checkAmount = a })

const methodItems = Object.entries(receiptMethodLabels).map(([value, label]) => ({ value, label }))
const brl = (n: number | string) => Number(n).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

async function save() {
  const i = props.installment
  if (!i) return
  error.value = ''
  if (!form.amount || form.amount <= 0) return void (error.value = 'Informe o valor')
  if (form.amount > Number(i.remaining)) return void (error.value = `Falta receber só ${brl(i.remaining)}`)
  if (form.method === 'check' && !form.bank) return void (error.value = 'Escolha o banco do cheque')
  saving.value = true
  const t = (s: string) => (s.trim() ? s.trim() : undefined)
  const { error: err } = await api.POST('/receivables/{id}/receipts', {
    params: { path: { id: i.id } },
    body: {
      amount: form.amount.toFixed(2),
      method: form.method,
      receivedOn: fullAccess.value ? form.receivedOn : undefined,
      notes: t(form.notes),
      check: form.method === 'check'
        ? {
            ispb: form.bank!.ispb,
            branch: onlyDigits(form.branch),
            account: form.account.trim().toUpperCase().replace(/\s/g, ''),
            number: onlyDigits(form.number),
            amount: (form.checkAmount ?? form.amount).toFixed(2),
            issueDate: today(),
            goodFor: t(form.goodFor),
            issuerName: form.issuerName.trim(),
            issuerDocument: t(form.issuerDocument),
          }
        : undefined,
    },
  })
  saving.value = false
  if (err) {
    error.value = apiErrorMessage(err)
    return
  }
  toast.add({ title: `Recebido ${brl(form.amount)} (${receiptMethodLabels[form.method].toLowerCase()})`, color: 'success' })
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
          <UInputNumber v-model="form.amount" :step-snapping="false" :min="0" :step="10" :format-options="{ style: 'currency', currency: 'BRL' }" class="w-full" aria-label="Valor recebido" />
        </UFormField>
        <UFormField label="Forma" class="col-span-6 sm:col-span-2">
          <USelect v-model="form.method" :items="methodItems" class="w-full" data-testid="receive-method" />
        </UFormField>
        <UFormField v-if="fullAccess" label="Data" class="col-span-6 sm:col-span-2">
          <UInput v-model="form.receivedOn" type="date" :max="today()" class="w-full" />
        </UFormField>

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
            <UInputNumber v-model="form.checkAmount" :step-snapping="false" :min="0" :step="10" :format-options="{ style: 'currency', currency: 'BRL' }" class="w-full" aria-label="Valor do cheque" />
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
