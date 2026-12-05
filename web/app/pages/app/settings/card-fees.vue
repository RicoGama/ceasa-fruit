<script setup lang="ts">
import type { CardAcquirer, CardFeeRate } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'card_fees.edit' })
useHead({ title: 'Maquininhas e taxas · CEASA Fruit' })

// Maquininhas de cartão (credenciadoras) e as taxas de cada uma: quanto a
// credenciadora desconta e quando o dinheiro cai (api/internal/cardfee).
// O recebimento em cartão vai usar para gravar o bruto, a taxa e o líquido.

const api = useApi()
const toast = useToast()

const showInactive = ref(false)
const { data, refresh } = await useAsyncData('card-acquirers', async () => {
  const { data } = await api.GET('/card-acquirers', { params: { query: { includeInactive: showInactive.value } } })
  return (data?.items ?? []) as CardAcquirer[]
}, { watch: [showInactive] })
useLiveRefresh('card_fees', refresh)
const acquirers = computed(() => data.value ?? [])

// Contas da empresa (onde o dinheiro da maquininha cai).
const { data: company } = await useAsyncData('company-accounts', async () => (await api.GET('/company')).data ?? null)
const accountItems = computed(() => [
  { value: null as number | null, label: 'Não informar' },
  ...(company.value?.bankAccounts ?? []).map(a => ({
    value: a.id as number | null,
    label: [a.label, a.institution ? bankLabel(a.institution) : a.legacyBank, a.branch && `ag. ${a.branch}`, a.number && `cc ${a.number}${a.numberDigit ? `-${a.numberDigit}` : ''}`].filter(Boolean).join(' · '),
  })),
])
const accountName = (id?: number | null) => accountItems.value.find(a => a.value === id && id != null)?.label

// --- Linhas da grade de taxas ---------------------------------------------------------------
type Modality = CardFeeRate['modality']
interface Row { key: string, modality: Modality, installments: number, label: string, defaultDays: number }
const rows: Row[] = [
  { key: 'debit:1', modality: 'debit', installments: 1, label: 'Débito', defaultDays: 1 },
  { key: 'pix:1', modality: 'pix', installments: 1, label: 'Pix na maquininha', defaultDays: 0 },
  { key: 'credit:1', modality: 'credit', installments: 1, label: 'Crédito à vista', defaultDays: 30 },
  ...Array.from({ length: 11 }, (_, i) => ({ key: `credit:${i + 2}`, modality: 'credit' as Modality, installments: i + 2, label: `Crédito ${i + 2}x`, defaultDays: 30 })),
]
const rowLabel = (r: Pick<CardFeeRate, 'modality' | 'installments'>) => rows.find(x => x.key === `${r.modality}:${r.installments}`)?.label ?? r.modality
const pct = (s: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 4 })}%`
const days = (n: number) => (n === 0 ? 'no dia' : `D+${n}`)

// --- Editor ------------------------------------------------------------------------------------
const open = ref(false)
const editing = ref<CardAcquirer | null>(null)
const form = reactive({
  name: '',
  bankAccountId: null as number | null,
  anticipateInstallments: false,
  active: true,
  notes: '',
  rates: {} as Record<string, { fee: number | null, days: number | null }>,
})
const saving = ref(false)
const formError = ref('')

function blankRates() {
  return Object.fromEntries(rows.map(r => [r.key, { fee: null as number | null, days: r.defaultDays as number | null }]))
}
function startNew() {
  editing.value = null
  Object.assign(form, { name: '', bankAccountId: null, anticipateInstallments: false, active: true, notes: '', rates: blankRates() })
  formError.value = ''
  open.value = true
}
function startEdit(a: CardAcquirer) {
  editing.value = a
  const rates = blankRates()
  for (const r of a.rates) rates[`${r.modality}:${r.installments}`] = { fee: Number(r.feePercent), days: r.settlementDays }
  Object.assign(form, {
    name: a.name, bankAccountId: a.bankAccountId ?? null, anticipateInstallments: a.anticipateInstallments,
    active: a.active, notes: a.notes ?? '', rates,
  })
  formError.value = ''
  open.value = true
}
// Repete o prazo do crédito à vista em 2x a 12x (o mais comum).
function copyCreditDays() {
  const d = form.rates['credit:1']?.days ?? 30
  for (let i = 2; i <= 12; i++) form.rates[`credit:${i}`]!.days = d
}

async function save() {
  formError.value = ''
  if (form.name.trim().length < 2) return void (formError.value = 'Informe o nome da maquininha')
  const rates: CardFeeRate[] = []
  for (const r of rows) {
    const v = form.rates[r.key]!
    if (v.fee == null) continue
    if (v.fee < 0 || v.fee >= 100) return void (formError.value = `${r.label}: a taxa vai de 0 a 99,99%`)
    rates.push({ modality: r.modality, installments: r.installments, feePercent: String(Math.round(v.fee * 10000) / 10000), settlementDays: v.days ?? r.defaultDays })
  }
  saving.value = true
  const body = {
    name: form.name.trim(),
    bankAccountId: form.bankAccountId ?? undefined,
    anticipateInstallments: form.anticipateInstallments,
    active: form.active,
    notes: form.notes.trim() || undefined,
    rates,
  }
  const a = editing.value
  const { error } = a
    ? await api.PUT('/card-acquirers/{id}', { params: { path: { id: a.id } }, body: { ...body, version: a.version } })
    : await api.POST('/card-acquirers', { body })
  saving.value = false
  if (error) return void (formError.value = apiErrorMessage(error))
  toast.add({ title: a ? 'Maquininha atualizada' : 'Maquininha cadastrada', color: 'success' })
  open.value = false
  await refresh()
}

// --- Simulador -------------------------------------------------------------------------------
const simOpen = ref(false)
const simFor = ref<CardAcquirer | null>(null)
const sim = reactive({ amount: 1000 as number | null, key: '' })
const simResult = ref<{ feePercent: string, fee: string, net: string, settlements: { number: number, date: string, amount: string }[] } | null>(null)
const simError = ref('')
const simOptions = computed(() => (simFor.value?.rates ?? []).map(r => ({ value: `${r.modality}:${r.installments}`, label: rowLabel(r) })))
function startSim(a: CardAcquirer) {
  simFor.value = a
  sim.key = simOptions.value[0]?.value ?? ''
  simResult.value = null
  simError.value = ''
  simOpen.value = true
}
async function runSim() {
  const a = simFor.value
  if (!a || !sim.amount || !sim.key) return
  const [modality, installments] = sim.key.split(':') as [Modality, string]
  const { data, error } = await api.GET('/card-acquirers/{id}/simulate', {
    params: { path: { id: a.id }, query: { amount: sim.amount.toFixed(2), modality, installments: Number(installments) } },
  })
  simError.value = error ? apiErrorMessage(error) : ''
  simResult.value = data ?? null
}
watch(() => [sim.amount, sim.key, simOpen.value], () => { if (simOpen.value) runSim() })
const brl = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
</script>

<template>
  <UDashboardPanel id="card-fees">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton label="Nova maquininha" icon="i-lucide-plus" data-testid="card-new" @click="startNew" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UPageCard
          title="Maquininhas e taxas"
          description="Quanto cada credenciadora desconta e em quantos dias o dinheiro cai. Cadastre como está no contrato (ou no app da credenciadora): o recebimento em cartão usa para separar o bruto, a taxa e o líquido."
        >
          <UCheckbox v-model="showInactive" label="Mostrar as inativas" />
          <ul class="mt-2 divide-y divide-default">
            <li v-for="a in acquirers" :key="a.id" class="py-4" data-testid="card-acquirer">
              <div class="flex flex-wrap items-start gap-3">
                <span class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-elevated">
                  <UIcon name="i-lucide-credit-card" class="size-5 text-muted" />
                </span>
                <div class="min-w-0 flex-1">
                  <p class="flex flex-wrap items-center gap-2 font-medium text-highlighted">
                    {{ a.name }}
                    <UBadge v-if="a.anticipateInstallments" label="Antecipa o parcelado" color="info" variant="subtle" size="sm" />
                    <UBadge v-if="!a.active" label="Inativa" color="neutral" variant="subtle" size="sm" />
                  </p>
                  <p v-if="accountName(a.bankAccountId)" class="text-xs text-muted">
                    Cai em {{ accountName(a.bankAccountId) }}
                  </p>
                  <p v-if="!a.rates.length" class="mt-1 text-sm text-warning">
                    Sem taxas cadastradas.
                  </p>
                  <div v-else class="mt-2 flex flex-wrap gap-1.5">
                    <span v-for="r in a.rates" :key="`${r.modality}:${r.installments}`" class="rounded-md bg-elevated px-2 py-1 text-xs text-default">
                      {{ rowLabel(r) }} <strong class="text-highlighted">{{ pct(r.feePercent) }}</strong> · {{ days(r.settlementDays) }}
                    </span>
                  </div>
                </div>
                <div class="flex basis-full justify-end gap-1 sm:basis-auto">
                  <AuditHistoryButton entity-type="card_acquirer" :entity-id="a.id" :title="a.name" />
                  <UButton label="Simular" size="sm" color="neutral" variant="ghost" icon="i-lucide-calculator" :disabled="!a.rates.length" data-testid="card-simulate" @click="startSim(a)" />
                  <UButton label="Editar" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" @click="startEdit(a)" />
                </div>
              </div>
            </li>
          </ul>
          <p v-if="!acquirers.length" class="py-6 text-center text-sm text-muted">
            Nenhuma maquininha cadastrada ainda.
          </p>
        </UPageCard>
      </div>

      <!-- Editor -->
      <UModal v-model:open="open" :title="editing ? `Editar “${editing.name}”` : 'Nova maquininha'" :ui="{ content: 'sm:max-w-2xl' }">
        <template #body>
          <form id="card-form" class="space-y-5" @submit.prevent="save">
            <div class="grid gap-4 sm:grid-cols-2">
              <UFormField label="Nome" required help="Ex.: Stone do caixa 1, Cielo do balcão">
                <UInput v-model="form.name" class="w-full" data-testid="card-name" />
              </UFormField>
              <UFormField label="Onde o dinheiro cai">
                <USelect v-model="form.bankAccountId" :items="accountItems" class="w-full" />
              </UFormField>
            </div>
            <USwitch
              v-model="form.anticipateInstallments"
              label="Antecipa o parcelado"
              description="Ligado: o parcelado cai todo de uma vez, no prazo da taxa. Desligado: cada parcela cai 30 dias depois da anterior."
            />

            <div>
              <div class="mb-2 flex flex-wrap items-end justify-between gap-2">
                <p class="text-sm font-medium text-highlighted">
                  Taxas
                </p>
                <UButton label="Repetir o prazo do crédito à vista em 2x a 12x" size="xs" color="neutral" variant="link" @click="copyCreditDays" />
              </div>
              <p class="mb-3 text-xs text-muted">
                Deixe a taxa em branco no que a maquininha não aceita. Prazo: dias corridos até o dinheiro cair (D+1 = no dia seguinte).
              </p>
              <div class="overflow-hidden rounded-lg border border-default">
                <div class="grid grid-cols-[1fr_8rem_7rem] gap-2 bg-elevated px-3 py-2 text-xs font-medium text-muted">
                  <span>Modalidade</span><span>Taxa (%)</span><span>Prazo (D+)</span>
                </div>
                <div v-for="r in rows" :key="r.key" class="grid grid-cols-[1fr_8rem_7rem] items-center gap-2 border-t border-default px-3 py-1.5" data-testid="card-rate-row">
                  <span class="text-sm" :class="form.rates[r.key]!.fee == null ? 'text-muted' : 'text-highlighted'">{{ r.label }}</span>
                  <UInputNumber
                    v-model="form.rates[r.key]!.fee"
                    :min="0"
                    :max="99.9999"
                    :step="0.01"
                    :step-snapping="false"
                    :format-options="{ minimumFractionDigits: 2, maximumFractionDigits: 4 }"
                    placeholder="—"
                    size="sm"
                    :increment="false"
                    :decrement="false"
                    :aria-label="`Taxa ${r.label}`"
                  />
                  <UInputNumber
                    v-model="form.rates[r.key]!.days"
                    :min="0"
                    :max="400"
                    :step="1"
                    size="sm"
                    :increment="false"
                    :decrement="false"
                    :class="form.rates[r.key]!.fee == null ? 'opacity-50' : ''"
                    :aria-label="`Prazo ${r.label}`"
                  />
                </div>
              </div>
            </div>

            <UFormField label="Observações">
              <UTextarea v-model="form.notes" :rows="2" placeholder="Ex.: contrato renovado em março; taxa negociada com o gerente" class="w-full" />
            </UFormField>
            <UCheckbox v-if="editing" v-model="form.active" label="Ativa" />
            <UAlert v-if="formError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="formError" />
          </form>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
            <UButton type="submit" form="card-form" label="Salvar" icon="i-lucide-check" :loading="saving" data-testid="card-save" />
          </div>
        </template>
      </UModal>

      <!-- Simulador -->
      <UModal v-model:open="simOpen" :title="simFor ? `Simular · ${simFor.name}` : 'Simular'">
        <template #body>
          <div class="space-y-4">
            <div class="grid gap-4 sm:grid-cols-2">
              <UFormField label="Valor cobrado">
                <MoneyInput v-model="sim.amount" aria-label="Valor cobrado" data-testid="sim-amount" />
              </UFormField>
              <UFormField label="Modalidade">
                <USelect v-model="sim.key" :items="simOptions" class="w-full" data-testid="sim-modality" />
              </UFormField>
            </div>
            <UAlert v-if="simError" color="error" variant="subtle" :title="simError" />
            <div v-if="simResult" class="space-y-3" data-testid="sim-result">
              <dl class="grid grid-cols-3 gap-3 text-sm">
                <div>
                  <dt class="text-muted">
                    Taxa ({{ pct(simResult.feePercent) }})
                  </dt>
                  <dd class="text-lg font-semibold text-error">
                    − {{ brl(simResult.fee) }}
                  </dd>
                </div>
                <div class="col-span-2">
                  <dt class="text-muted">
                    Líquido (cai na conta)
                  </dt>
                  <dd class="text-lg font-bold text-highlighted" data-testid="sim-net">
                    {{ brl(simResult.net) }}
                  </dd>
                </div>
              </dl>
              <ul class="divide-y divide-default rounded-lg border border-default text-sm">
                <li v-for="s in simResult.settlements" :key="s.number" class="flex justify-between px-3 py-2">
                  <span class="text-muted">{{ simResult.settlements.length > 1 ? `Parcela ${s.number}` : 'Repasse' }} · {{ formatDate(`${s.date}T12:00:00`) }}</span>
                  <span class="font-medium text-highlighted">{{ brl(s.amount) }}</span>
                </li>
              </ul>
              <p class="text-xs text-muted">
                Datas em dias corridos a partir de hoje. A credenciadora pode jogar para o próximo dia útil.
              </p>
            </div>
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
