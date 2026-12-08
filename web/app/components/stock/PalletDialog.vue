<script setup lang="ts">
// Lançar pallets: saíram com o cliente, voltaram, vieram do fornecedor ou
// foram devolvidos. Da venda, já vem com o cliente e a venda.
//   <StockPalletDialog v-model:open="open" :preset="{ kind: 'lent', saleId, saleNumber, party }" @saved="..." />
type Kind = keyof typeof palletKindLabels
export interface PalletPreset {
  kind?: Kind
  party?: { id: number, name: string } | null
  saleId?: number
  saleNumber?: number
}

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ preset?: PalletPreset | null }>()
const emit = defineEmits<{ saved: [] }>()

const api = useApi()
const toast = useToast()
const today = () => new Date().toLocaleDateString('sv-SE')
const form = reactive({ kind: 'lent' as Kind, partyId: null as number | null, quantity: 1 as number | null, occurredOn: today(), notes: '' })
const saving = ref(false)
const error = ref('')
const forCustomer = computed(() => form.kind === 'lent' || form.kind === 'returned')
const fromSale = computed(() => !!props.preset?.saleId)

// Trocou cliente ↔ fornecedor na tela: a pessoa escolhida não serve mais.
const partyKey = (k: Kind) => (k === 'lent' || k === 'returned' ? 'c' : 's')
let presetKind: Kind | null = null
watch(() => form.kind, (k, old) => {
  if (k === presetKind) return void (presetKind = null) // veio do preset, não da pessoa
  if (!fromSale.value && partyKey(k) !== partyKey(old)) form.partyId = null
})
watch(open, (o) => {
  if (!o) return
  const p = props.preset ?? {}
  const kind = p.kind ?? 'lent'
  presetKind = kind !== form.kind ? kind : null
  Object.assign(form, { kind, partyId: p.party?.id ?? null, quantity: 1, occurredOn: today(), notes: '' })
  error.value = ''
})

const kindItems = computed(() => (Object.keys(palletKindLabels) as Kind[])
  .filter(k => !fromSale.value || k === 'lent' || k === 'returned')
  .map(k => ({ value: k, label: palletKindLabels[k] })))

async function save() {
  error.value = ''
  if (!fromSale.value && !form.partyId) return void (error.value = forCustomer.value ? 'Escolha o cliente' : 'Escolha o fornecedor')
  if (!form.quantity || form.quantity < 1) return void (error.value = 'Informe quantos pallets')
  saving.value = true
  const { error: err } = await api.POST('/pallets/movements', {
    body: {
      kind: form.kind,
      partyId: form.partyId ?? undefined,
      quantity: form.quantity,
      occurredOn: form.occurredOn,
      saleId: props.preset?.saleId,
      notes: form.notes.trim() || undefined,
    },
  })
  saving.value = false
  if (err) return void (error.value = apiErrorMessage(err))
  toast.add({ title: `${form.quantity} ${form.quantity === 1 ? 'pallet' : 'pallets'} · ${palletKindLabels[form.kind].toLowerCase()}`, color: 'success' })
  open.value = false
  emit('saved')
}
</script>

<template>
  <UModal
    v-model:open="open"
    title="Lançar pallets"
    :description="preset?.saleNumber ? `Venda nº ${preset.saleNumber}${preset.party ? ` · ${preset.party.name}` : ''}` : 'Saída e volta de pallets de clientes e fornecedores'"
  >
    <template #body>
      <form id="pallet-form" class="grid grid-cols-2 gap-3" data-testid="pallet-form" @submit.prevent="save">
        <UFormField label="O que aconteceu" class="col-span-2">
          <URadioGroup v-model="form.kind" :items="kindItems" orientation="vertical" data-testid="pallet-kind" />
        </UFormField>
        <UFormField v-if="!fromSale" :label="forCustomer ? 'Cliente' : 'Fornecedor'" class="col-span-2">
          <PartySelect :key="forCustomer ? 'c' : 's'" v-model="form.partyId" :source="forCustomer ? 'customers' : 'suppliers'" :current="preset?.kind && partyKey(preset.kind) === partyKey(form.kind) ? preset.party ?? null : null" data-testid="pallet-party" />
        </UFormField>
        <UFormField label="Quantos pallets">
          <UInputNumber v-model="form.quantity" :min="1" :max="10000" class="w-full" data-testid="pallet-quantity" />
        </UFormField>
        <UFormField label="Data">
          <UInput v-model="form.occurredOn" type="date" :max="today()" class="w-full" />
        </UFormField>
        <UFormField label="Observação" class="col-span-2">
          <UInput v-model="form.notes" maxlength="300" class="w-full" placeholder="Ex.: placa do caminhão, quem levou" />
        </UFormField>
        <UAlert v-if="error" class="col-span-2" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      </form>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
        <UButton type="submit" form="pallet-form" label="Lançar" icon="i-lucide-check" :loading="saving" data-testid="pallet-save" />
      </div>
    </template>
  </UModal>
</template>
