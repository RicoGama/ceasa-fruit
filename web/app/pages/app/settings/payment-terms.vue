<script setup lang="ts">
import type { PaymentTerm } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'payment_terms.edit' })
useHead({ title: 'Condições de pagamento · CEASA Fruit' })

// Condições de pagamento: "à vista", "30 dias", "7/14/21"... Cada uma é a
// lista de dias até o vencimento de cada parcela (api/internal/paymentterm).

const api = useApi()
const toast = useToast()
const confirm = useConfirm()

const showInactive = ref(false)
const { data, refresh } = await useAsyncData('payment-terms-page', async () => {
  const { data } = await api.GET('/payment-terms', { params: { query: { includeInactive: showInactive.value } } })
  return (data?.items ?? []) as PaymentTerm[]
}, { watch: [showInactive] })
useLiveRefresh('payment_terms', refresh)
const terms = computed(() => data.value ?? [])

// --- Formulário (nova / editar) --------------------------------------------------------
const open = ref(false)
const editing = ref<PaymentTerm | null>(null)
const form = reactive({ name: '', days: [] as string[], active: true })
const saving = ref(false)
const formError = ref('')

function startNew() {
  editing.value = null
  Object.assign(form, { name: '', days: [], active: true })
  formError.value = ''
  open.value = true
}

function startEdit(t: PaymentTerm) {
  editing.value = t
  Object.assign(form, { name: t.name, days: t.days.map(String), active: t.active })
  formError.value = ''
  open.value = true
}

// Os prazos podem ser digitados em qualquer ordem: a tela ordena (números
// válidos em ordem crescente; o que não for número fica no fim, para o aviso).
watch(() => form.days.slice(), (list) => {
  const nums = list.filter(d => /^\d+$/.test(d.trim())).map(d => String(Number(d.trim())))
  const other = list.filter(d => !/^\d+$/.test(d.trim()))
  const sorted = [...new Set(nums)].sort((a, b) => Number(a) - Number(b)).concat(other)
  if (sorted.join(',') !== list.join(',')) form.days = sorted
})

// Os prazos digitados como etiquetas ("7", "14", "21"), em números.
const days = computed(() => form.days.map(d => Number(d.trim())))
const daysProblem = computed(() => {
  const d = days.value
  if (!d.length) return 'Informe os dias de cada parcela'
  if (d.some(n => !Number.isInteger(n) || n < 0 || n > 730)) return 'Cada prazo é um número de 0 a 730 dias'
  if (d.some((n, i) => i > 0 && n <= d[i - 1]!)) return 'Em ordem, sem repetir: cada parcela vence depois da anterior'
  if (d.length > 24) return 'Máximo de 24 parcelas'
  return ''
})
const autoName = computed(() => {
  const d = days.value
  if (daysProblem.value) return ''
  if (d.length === 1) return d[0] === 0 ? 'À vista' : `${d[0]} dias`
  return d[0] === 0 ? `Entrada + ${d.slice(1).join('/')}` : d.join('/')
})

// --- Prévia das parcelas (a conta é a mesma da API: os centavos fecham) --------------
const previewAmount = ref(1000)
const preview = ref<{ number: number, dueDate: string, amount: string }[]>([])
let previewTimer: ReturnType<typeof setTimeout> | undefined
watch([days, previewAmount, open], () => {
  clearTimeout(previewTimer)
  if (!open.value || daysProblem.value || !(previewAmount.value >= 0)) {
    preview.value = []
    return
  }
  previewTimer = setTimeout(async () => {
    const { data } = await api.GET('/payment-terms/schedule', {
      params: { query: { days: days.value, amount: previewAmount.value.toFixed(2) } },
    })
    preview.value = data?.installments ?? []
  }, 250)
})
onScopeDispose(() => clearTimeout(previewTimer))

async function save() {
  formError.value = daysProblem.value
  if (formError.value) return
  saving.value = true
  const body = { name: form.name.trim(), days: days.value }
  const t = editing.value
  const { error } = t
    ? await api.PUT('/payment-terms/{id}', { params: { path: { id: t.id } }, body: { ...body, active: form.active, version: t.version } })
    : await api.POST('/payment-terms', { body })
  saving.value = false
  if (error) {
    formError.value = apiErrorMessage(error)
    return
  }
  toast.add({ title: t ? 'Condição atualizada' : 'Condição cadastrada', color: 'success' })
  open.value = false
  await refresh()
}

async function deactivate(t: PaymentTerm) {
  const ok = await confirm({
    title: `Inativar “${t.name}”?`,
    description: 'Ela deixa de aparecer para escolher. Fornecedores e clientes que já usam continuam com ela.',
    confirmLabel: 'Inativar',
    color: 'warning',
  })
  if (!ok) return
  const { error } = await api.DELETE('/payment-terms/{id}', { params: { path: { id: t.id } } })
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  toast.add({ title: 'Condição inativada', color: 'success' })
  await refresh()
}

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
</script>

<template>
  <UDashboardPanel id="payment-terms">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton label="Nova condição" icon="i-lucide-plus" @click="startNew" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UPageCard
          title="Condições de pagamento"
          description="Prazos usados nas vendas e compras. O valor é dividido em parcelas iguais; os centavos que sobram vão para as primeiras."
        >
          <UCheckbox v-model="showInactive" label="Mostrar as inativas" />
          <ul class="mt-2 divide-y divide-default">
            <li v-for="t in terms" :key="t.id" class="flex flex-wrap items-center gap-3 py-3" data-testid="payment-term">
              <div class="min-w-0 flex-1">
                <p class="font-medium text-highlighted">
                  {{ t.name }}
                  <UBadge v-if="!t.active" label="Inativa" color="neutral" variant="subtle" size="sm" class="ml-1" />
                </p>
                <p class="text-sm text-muted">
                  {{ termDescription(t.days) }}
                </p>
              </div>
              <div class="flex gap-1">
                <AuditHistoryButton entity-type="payment_term" :entity-id="t.id" :title="t.name" />
                <UButton label="Editar" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" @click="startEdit(t)" />
                <UButton v-if="t.active" label="Inativar" size="sm" color="warning" variant="ghost" icon="i-lucide-archive" @click="deactivate(t)" />
              </div>
            </li>
          </ul>
        </UPageCard>
      </div>

      <UModal v-model:open="open" :title="editing ? `Editar “${editing.name}”` : 'Nova condição de pagamento'">
        <template #body>
          <form id="payment-term-form" class="space-y-4" @submit.prevent="save">
            <UFormField
              label="Dias de cada parcela"
              help="Digite e tecle Enter a cada parcela, em qualquer ordem. Ex.: 7, 14 e 21; ou 0 e 30 para entrada + 30 dias."
            >
              <UInputTags v-model="form.days" placeholder="Ex.: 30" class="w-full" data-testid="term-days" />
            </UFormField>
            <UFormField label="Nome" help="Opcional">
              <UInput v-model="form.name" :placeholder="autoName || 'Automático'" class="w-full" />
            </UFormField>
            <UCheckbox v-if="editing" v-model="form.active" label="Ativa" />

            <div v-if="preview.length" class="rounded-xl bg-elevated/60 p-3 text-sm">
              <div class="mb-2 flex flex-wrap items-center gap-2">
                <span class="text-muted">Exemplo com</span>
                <UInputNumber
                  v-model="previewAmount"
                  :min="0"
                  :step="100"
                  :format-options="{ style: 'currency', currency: 'BRL' }"
                  size="sm"
                  class="w-40"
                />
                <span class="text-muted">emitido hoje:</span>
              </div>
              <ul class="space-y-1">
                <li v-for="p in preview" :key="p.number" class="flex justify-between gap-3">
                  <span>{{ p.number }}ª parcela · vence {{ formatDate(`${p.dueDate}T12:00:00`) }}</span>
                  <span class="font-medium text-highlighted">{{ money(p.amount) }}</span>
                </li>
              </ul>
            </div>

            <UAlert v-if="formError || (form.days.length && daysProblem)" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="formError || daysProblem" />
          </form>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
            <UButton type="submit" form="payment-term-form" label="Salvar" icon="i-lucide-check" :loading="saving" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
