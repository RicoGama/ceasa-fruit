<script setup lang="ts">
import type { TaxGroup, TaxRule } from '~/types'

// Edita um grupo fiscal: as regras de imposto dentro do estado e para outro
// estado e quem (o contador) conferiu. Salvar sem o nome do contador tira a
// marca de validado; a nota em produção só sai com o grupo validado.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ group: TaxGroup | null, canEdit: boolean }>()
const emit = defineEmits<{ saved: [TaxGroup] }>()

const api = useApi()
const toast = useToast()

type Dest = 'internal' | 'interstate'
interface RuleState {
  enabled: boolean
  cfop: string
  icmsCst: string
  icmsRate: number
  pisCst: string
  pisRate: number
  cofinsCst: string
  cofinsRate: number
  ibsCbsCst: string
  ibsCbsClass: string
}
const defaults: Record<Dest, RuleState> = {
  internal: { enabled: true, cfop: '5102', icmsCst: '40', icmsRate: 0, pisCst: '06', pisRate: 0, cofinsCst: '06', cofinsRate: 0, ibsCbsCst: '', ibsCbsClass: '' },
  interstate: { enabled: false, cfop: '6102', icmsCst: '40', icmsRate: 0, pisCst: '06', pisRate: 0, cofinsCst: '06', cofinsRate: 0, ibsCbsCst: '', ibsCbsClass: '' },
}
const state = reactive({
  name: '',
  description: '',
  validatedBy: '',
  rules: { internal: { ...defaults.internal }, interstate: { ...defaults.interstate } } as Record<Dest, RuleState>,
})
const dests: { key: Dest, label: string, hint: string }[] = [
  { key: 'internal', label: 'Dentro do estado', hint: 'CFOP começa com 5' },
  { key: 'interstate', label: 'Para outro estado', hint: 'CFOP começa com 6' },
]

function fill() {
  const g = props.group
  state.name = g?.name ?? ''
  state.description = g?.description ?? ''
  state.validatedBy = g?.validatedBy ?? ''
  for (const d of ['internal', 'interstate'] as Dest[]) {
    const r = g?.rules.find(x => x.destination === d)
    state.rules[d] = r
      ? {
          enabled: true, cfop: r.cfop, icmsCst: r.icmsCst, icmsRate: Number(r.icmsRate), pisCst: r.pisCst, pisRate: Number(r.pisRate),
          cofinsCst: r.cofinsCst, cofinsRate: Number(r.cofinsRate), ibsCbsCst: r.ibsCbsCst ?? '', ibsCbsClass: r.ibsCbsClass ?? '',
        }
      : { ...defaults[d], enabled: !g && d === 'internal' }
  }
}
watch(open, (v) => { if (v) fill() }, { immediate: true })

const saving = ref(false)
async function save() {
  if (state.name.trim().length < 2) return void toast.add({ title: 'Dê um nome ao grupo', color: 'error' })
  const rules: TaxRule[] = []
  for (const d of ['internal', 'interstate'] as Dest[]) {
    const r = state.rules[d]
    if (!r.enabled) continue
    rules.push({
      destination: d, cfop: r.cfop.trim(), icmsCst: r.icmsCst.trim(), icmsRate: String(r.icmsRate ?? 0),
      pisCst: r.pisCst.trim(), pisRate: String(r.pisRate ?? 0), cofinsCst: r.cofinsCst.trim(), cofinsRate: String(r.cofinsRate ?? 0),
      ibsCbsCst: r.ibsCbsCst.trim() || undefined, ibsCbsClass: r.ibsCbsClass.trim() || undefined,
    })
  }
  const fields = {
    name: state.name.trim(),
    description: state.description.trim() || undefined,
    validatedBy: state.validatedBy.trim() || undefined,
    rules,
  }
  saving.value = true
  const res = props.group
    ? await api.PUT('/fiscal/tax-groups/{id}', { params: { path: { id: props.group.id } }, body: { ...fields, version: props.group.version } })
    : await api.POST('/fiscal/tax-groups', { body: fields })
  saving.value = false
  if (res.error) return void toast.add({ title: apiErrorSummary(res.error), color: 'error' })
  emit('saved', res.data as TaxGroup)
  open.value = false
  toast.add({ title: 'Grupo fiscal salvo', color: 'success' })
}
</script>

<template>
  <USlideover v-model:open="open" :title="group ? group.name : 'Novo grupo fiscal'" :ui="{ content: 'sm:max-w-xl' }">
    <template #body>
      <form class="space-y-5" data-testid="tax-group-form" @submit.prevent="save">
        <UFormField label="Nome" required>
          <UInput v-model="state.name" :disabled="!canEdit" class="w-full" placeholder="Ex.: Hortifrúti in natura" data-testid="tax-group-name" />
        </UFormField>
        <UFormField label="Descrição" help="Que produtos entram neste grupo">
          <UTextarea v-model="state.description" :disabled="!canEdit" :rows="2" class="w-full" />
        </UFormField>

        <div v-for="d in dests" :key="d.key" class="rounded-xl border border-default p-3" :data-testid="`tax-rule-${d.key}`">
          <USwitch v-model="state.rules[d.key].enabled" :disabled="!canEdit" :label="d.label" :description="d.hint" />
          <div v-if="state.rules[d.key].enabled" class="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-3">
            <UFormField label="CFOP">
              <UInput v-model="state.rules[d.key].cfop" :disabled="!canEdit" inputmode="numeric" maxlength="4" class="w-full" data-testid="rule-cfop" />
            </UFormField>
            <UFormField label="CST / CSOSN do ICMS">
              <UInput v-model="state.rules[d.key].icmsCst" :disabled="!canEdit" inputmode="numeric" maxlength="3" class="w-full" data-testid="rule-icms-cst" />
            </UFormField>
            <UFormField label="Alíquota ICMS (%)">
              <UInputNumber v-model="state.rules[d.key].icmsRate" :step-snapping="false" :disabled="!canEdit" :min="0" :max="100" :format-options="{ maximumFractionDigits: 2 }" class="w-full" />
            </UFormField>
            <UFormField label="CST do PIS">
              <UInput v-model="state.rules[d.key].pisCst" :disabled="!canEdit" inputmode="numeric" maxlength="2" class="w-full" />
            </UFormField>
            <UFormField label="Alíquota PIS (%)">
              <UInputNumber v-model="state.rules[d.key].pisRate" :step-snapping="false" :disabled="!canEdit" :min="0" :max="100" :format-options="{ maximumFractionDigits: 2 }" class="w-full" />
            </UFormField>
            <div class="hidden sm:block" />
            <UFormField label="CST da COFINS">
              <UInput v-model="state.rules[d.key].cofinsCst" :disabled="!canEdit" inputmode="numeric" maxlength="2" class="w-full" />
            </UFormField>
            <UFormField label="Alíquota COFINS (%)">
              <UInputNumber v-model="state.rules[d.key].cofinsRate" :step-snapping="false" :disabled="!canEdit" :min="0" :max="100" :format-options="{ maximumFractionDigits: 2 }" class="w-full" />
            </UFormField>
            <div class="hidden sm:block" />
            <UFormField label="CST IBS/CBS" help="Reforma tributária">
              <UInput v-model="state.rules[d.key].ibsCbsCst" :disabled="!canEdit" inputmode="numeric" maxlength="3" class="w-full" />
            </UFormField>
            <UFormField label="cClassTrib" help="6 dígitos">
              <UInput v-model="state.rules[d.key].ibsCbsClass" :disabled="!canEdit" inputmode="numeric" maxlength="6" class="w-full" />
            </UFormField>
          </div>
        </div>

        <UFormField
          label="Validado pelo contador"
          help="Nome de quem conferiu as regras. Em produção, a nota só sai com o grupo validado. Mudar as regras sem este nome tira a validação."
        >
          <UInput v-model="state.validatedBy" :disabled="!canEdit" class="w-full" placeholder="Nome do contador" data-testid="tax-group-validated-by" />
        </UFormField>
        <p v-if="group?.validatedAt" class="text-xs text-muted">
          Validado em {{ formatDateTime(group.validatedAt) }}.
        </p>
      </form>
    </template>
    <template v-if="canEdit" #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
        <UButton label="Salvar" icon="i-lucide-check" :loading="saving" data-testid="save-tax-group" @click="save" />
      </div>
    </template>
  </USlideover>
</template>
