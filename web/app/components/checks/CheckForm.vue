<script setup lang="ts">
import type { CheckDetail, CompanyAccountOption } from '~/types'

// Cadastrar ou corrigir um cheque (recebido ou emitido), numa janela.
//   <ChecksCheckForm v-model:open="open" direction="received" :check="null" @saved="..." />
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{
  direction: 'received' | 'issued'
  check: CheckDetail | null // null = novo
  accounts: CompanyAccountOption[]
}>()
const emit = defineEmits<{ saved: [CheckDetail] }>()

const api = useApi()
const toast = useToast()

const today = () => new Date().toLocaleDateString('sv-SE') // AAAA-MM-DD no fuso do aparelho

function empty() {
  return {
    bank: null as BankChoice | null,
    branch: '',
    account: '',
    number: '',
    amount: null as number | null,
    issueDate: today(),
    goodFor: '',
    issuerName: '',
    issuerDocument: '',
    partyId: null as number | null,
    companyAccountId: (props.accounts.find(a => a.isDefault) ?? props.accounts[0])?.id as number | undefined,
    notes: '',
  }
}
const form = reactive(empty())
const saving = ref(false)
const error = ref('')

watch(open, (o) => {
  if (!o) return
  error.value = ''
  const c = props.check
  Object.assign(form, empty(), c
    ? {
        bank: { ispb: c.bank.ispb, code: c.bank.code, name: c.bank.shortName },
        branch: c.branch, account: c.account, number: c.number, amount: Number(c.amount),
        issueDate: c.issueDate, goodFor: c.goodFor === c.issueDate ? '' : c.goodFor,
        issuerName: c.issuerName, issuerDocument: c.issuerDocument ? formatDocument(c.issuerDocument) : '',
        partyId: c.party?.id ?? null, companyAccountId: c.companyAccountId ?? undefined, notes: c.notes ?? '',
      }
    : {})
})

const received = computed(() => props.direction === 'received')
const accountItems = computed(() => props.accounts.map(a => ({ value: a.id, label: a.label })))

async function save() {
  error.value = ''
  if (!form.bank) return void (error.value = 'Escolha o banco do cheque')
  if (!form.amount || form.amount <= 0) return void (error.value = 'Informe o valor')
  if (form.goodFor && form.goodFor < form.issueDate) return void (error.value = 'O "bom para" não pode ser antes da emissão')
  saving.value = true
  const t = (s: string) => (s.trim() ? s.trim() : undefined)
  const body = {
    ispb: form.bank.ispb,
    branch: onlyDigits(form.branch),
    account: form.account.trim().toUpperCase().replace(/\s/g, ''),
    number: onlyDigits(form.number),
    amount: form.amount.toFixed(2),
    issueDate: form.issueDate,
    goodFor: t(form.goodFor),
    issuerName: form.issuerName.trim(),
    issuerDocument: t(form.issuerDocument),
    partyId: form.partyId ?? undefined,
    companyAccountId: received.value ? undefined : form.companyAccountId,
    notes: t(form.notes),
  }
  const c = props.check
  const res = c
    ? await api.PUT('/checks/{id}', { params: { path: { id: c.id } }, body: { ...body, version: c.version } })
    : await api.POST('/checks', { body: { ...body, direction: props.direction } })
  saving.value = false
  if (res.error) {
    error.value = apiErrorMessage(res.error)
    return
  }
  toast.add({ title: c ? 'Cheque corrigido' : 'Cheque cadastrado', color: 'success' })
  open.value = false
  emit('saved', res.data as CheckDetail)
}
</script>

<template>
  <UModal v-model:open="open" :title="check ? 'Corrigir cheque' : received ? 'Cheque recebido' : 'Cheque emitido pela empresa'" :ui="{ content: 'sm:max-w-2xl' }">
    <template #body>
      <form id="check-form" class="grid grid-cols-6 gap-3" @submit.prevent="save">
        <UFormField label="Banco" class="col-span-6">
          <BankSelect v-model="form.bank" />
        </UFormField>
        <UFormField label="Agência" class="col-span-2">
          <UInput v-model="form.branch" inputmode="numeric" class="w-full" />
        </UFormField>
        <UFormField label="Conta" help="Com o dígito: 12345-6" class="col-span-2">
          <UInput v-model="form.account" class="w-full" />
        </UFormField>
        <UFormField label="Nº do cheque" class="col-span-2">
          <UInput v-model="form.number" inputmode="numeric" class="w-full" />
        </UFormField>
        <UFormField label="Valor" class="col-span-6 sm:col-span-2">
          <UInputNumber :step-snapping="false" v-model="form.amount" :min="0" :step="10" :format-options="{ style: 'currency', currency: 'BRL' }" class="w-full" />
        </UFormField>
        <UFormField label="Emissão" class="col-span-3 sm:col-span-2">
          <UInput v-model="form.issueDate" type="date" class="w-full" />
        </UFormField>
        <UFormField label="Bom para" help="Vazio = à vista" class="col-span-3 sm:col-span-2">
          <UInput v-model="form.goodFor" type="date" :min="form.issueDate" class="w-full" />
        </UFormField>

        <template v-if="received">
          <UFormField label="Emitente (titular da conta)" class="col-span-6 sm:col-span-4">
            <UInput v-model="form.issuerName" class="w-full" />
          </UFormField>
          <UFormField label="CPF/CNPJ do emitente" class="col-span-6 sm:col-span-2">
            <UInput v-model="form.issuerDocument" class="w-full" @blur="form.issuerDocument = formatDocument(form.issuerDocument)" />
          </UFormField>
          <UFormField label="Recebido de (cliente)" help="Quem deu o cheque; pode ser de terceiro" class="col-span-6">
            <PartySelect v-model="form.partyId" source="customers" :current="check?.party" />
          </UFormField>
        </template>
        <template v-else>
          <UFormField label="Conta da empresa" class="col-span-6 sm:col-span-3">
            <USelect v-model="form.companyAccountId" :items="accountItems" placeholder="Escolha a conta" class="w-full" />
          </UFormField>
          <UFormField label="Pago a (fornecedor)" class="col-span-6 sm:col-span-3">
            <PartySelect v-model="form.partyId" source="suppliers" :current="check?.party" />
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
        <UButton type="submit" form="check-form" label="Salvar" icon="i-lucide-check" :loading="saving" />
      </div>
    </template>
  </UModal>
</template>
