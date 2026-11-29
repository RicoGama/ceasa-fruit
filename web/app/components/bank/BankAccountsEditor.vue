<script setup lang="ts">
// Lista de contas bancárias editável (fornecedor, cliente e empresa).
// Altera diretamente a lista recebida (a mesma que o UForm valida).
//
//   <BankAccountsEditor :accounts="state.bankAccounts" name="bankAccounts" />
//   <BankAccountsEditor :accounts="state.bankAccounts" name="bankAccounts" for-company />
const props = defineProps<{
  accounts: BankAccountRow[]
  // Caminho no formulário, para as mensagens de erro ("bankAccounts.0.branch").
  name: string
  // Empresa: mostra os campos de boleto (carteira, convênio).
  forCompany?: boolean
}>()

const accountTypeOptions = toOptions(bankAccountTypeLabels)

function add() {
  props.accounts.push(emptyBankAccount(props.accounts.length === 0))
}

function remove(i: number) {
  const wasDefault = props.accounts[i]!.isDefault
  props.accounts.splice(i, 1)
  // Tirou a principal: a primeira que sobrou passa a ser.
  if (wasDefault && props.accounts.length) props.accounts[0]!.isDefault = true
}

// Só uma principal.
function makeDefault(i: number) {
  props.accounts.forEach((a, j) => { a.isDefault = j === i })
}

const field = (i: number, f: string) => `${props.name}.${i}.${f}`
</script>

<template>
  <div class="space-y-4">
    <div
      v-for="(a, i) in accounts"
      :key="a.id ?? `new-${i}`"
      class="rounded-xl border border-default p-4"
      :class="a.isDefault ? 'bg-accent-soft/40' : ''"
      data-testid="bank-account"
    >
      <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <UBadge v-if="a.isDefault" label="Principal" color="primary" variant="subtle" icon="i-lucide-star" />
          <UButton v-else label="Tornar principal" size="xs" color="neutral" variant="ghost" icon="i-lucide-star" @click="makeDefault(i)" />
          <span v-if="a.label" class="text-sm font-medium text-highlighted">{{ a.label }}</span>
        </div>
        <UButton
          label="Remover"
          size="xs"
          color="error"
          variant="ghost"
          icon="i-lucide-trash-2"
          :aria-label="`Remover a conta ${i + 1}`"
          @click="remove(i)"
        />
      </div>

      <UAlert
        v-if="!a.bank && a.legacyBank"
        class="mb-3"
        color="warning"
        variant="subtle"
        icon="i-lucide-circle-help"
        :title="`Banco digitado antes: “${a.legacyBank}”`"
        description="Escolha abaixo o banco certo na lista do Banco Central."
      />

      <div class="grid grid-cols-6 gap-3 sm:grid-cols-12">
        <UFormField label="Banco" :name="field(i, 'bank')" class="col-span-6 sm:col-span-12 lg:col-span-6">
          <BankSelect v-model="a.bank" />
        </UFormField>
        <UFormField label="Agência" :name="field(i, 'branch')" class="col-span-4 sm:col-span-3 lg:col-span-2">
          <UInput v-model="a.branch" inputmode="numeric" placeholder="0001" class="w-full" />
        </UFormField>
        <UFormField label="Dígito" :name="field(i, 'branchDigit')" class="col-span-2 sm:col-span-2 lg:col-span-1">
          <UInput v-model="a.branchDigit" maxlength="1" class="w-full" />
        </UFormField>
        <UFormField label="Conta" :name="field(i, 'number')" class="col-span-4 sm:col-span-4 lg:col-span-2">
          <UInput v-model="a.number" inputmode="numeric" class="w-full" />
        </UFormField>
        <UFormField label="Dígito" :name="field(i, 'numberDigit')" class="col-span-2 sm:col-span-3 lg:col-span-1">
          <UInput v-model="a.numberDigit" maxlength="2" class="w-full" />
        </UFormField>
        <UFormField label="Tipo de conta" :name="field(i, 'accountType')" class="col-span-6 sm:col-span-4">
          <USelect v-model="a.accountType" :items="accountTypeOptions" class="w-full" />
        </UFormField>
        <UFormField label="Apelido" :name="field(i, 'label')" class="col-span-6 sm:col-span-8" help="Opcional. Ex.: Conta da cobrança">
          <UInput v-model="a.label" class="w-full" />
        </UFormField>
        <UFormField label="Titular (se for outra pessoa)" :name="field(i, 'holderName')" class="col-span-6 sm:col-span-7">
          <UInput v-model="a.holderName" class="w-full" />
        </UFormField>
        <UFormField label="CPF/CNPJ do titular" :name="field(i, 'holderDocument')" class="col-span-6 sm:col-span-5">
          <UInput v-model="a.holderDocument" class="w-full" @blur="a.holderDocument = formatDocument(a.holderDocument)" />
        </UFormField>

        <template v-if="forCompany">
          <div class="col-span-6 flex items-center sm:col-span-12">
            <UCheckbox v-model="a.issuesBoleto" label="Emite boleto por esta conta" />
          </div>
          <template v-if="a.issuesBoleto">
            <UFormField label="Carteira" :name="field(i, 'boletoWallet')" class="col-span-6 sm:col-span-4">
              <UInput v-model="a.boletoWallet" placeholder="Ex.: 109" class="w-full" />
            </UFormField>
            <UFormField label="Convênio / código do beneficiário" :name="field(i, 'boletoAgreement')" class="col-span-6 sm:col-span-8">
              <UInput v-model="a.boletoAgreement" class="w-full" />
            </UFormField>
          </template>
        </template>
      </div>
    </div>

    <p v-if="!accounts.length" class="text-sm text-muted">
      Nenhuma conta bancária.
    </p>
    <UButton label="Adicionar conta" icon="i-lucide-plus" color="neutral" variant="outline" @click="add" />
  </div>
</template>
