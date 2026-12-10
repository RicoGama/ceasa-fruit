<script setup lang="ts">
import type { CashRegister, CashSession } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'cash.operate' })
useHead({ title: 'Caixa · CEASA Fruit' })

// O caixa do turno de quem está logado (api/internal/receivable/cash.go):
// abre com o troco, recebe pelas vendas, sangria e suprimento, e fecha com o
// valor contado. O caixa abre num balcão (são dois balcões de faturamento;
// cada um com no máximo um caixa aberto). Embaixo, os caixas anteriores.

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const route = useRoute()

const { data: current, refresh } = await useAsyncData('cash-current', async () => {
  const { data } = await api.GET('/cash/current')
  return (data?.session ?? null) as CashSession | null
})
const { data: history, refresh: refreshHistory } = await useAsyncData('cash-sessions', async () => {
  const { data } = await api.GET('/cash/sessions', { params: { query: { limit: 30 } } })
  return (data?.items ?? []) as CashSession[]
})
const { data: registers, refresh: refreshRegisters } = await useAsyncData('cash-registers', async () => {
  const { data } = await api.GET('/cash/registers', { params: { query: { all: true } } })
  return (data?.items ?? []) as CashRegister[]
})
useLiveRefresh('cash', async () => { await Promise.all([refresh(), refreshHistory(), refreshRegisters()]) })
useLiveRefresh('receivables', refresh)

const money = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const when = (s: string) => new Date(s).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })

// --- Abrir ------------------------------------------------------------------------------
const opening = ref<number | null>(0)
const busy = ref(false)
// Com mais de um box, os balcões do box atual vêm primeiro e o nome leva o box.
const boxes = useUnits()
const activeRegisters = computed(() => (registers.value ?? []).filter(r => r.active)
  .sort((a, b) => Number(b.unitId === boxes.current.value) - Number(a.unitId === boxes.current.value)))
const registerLabel = (r: CashRegister) => boxes.multi.value ? `${r.unitName} · ${r.name}` : r.name
const registerItems = computed(() => activeRegisters.value.map(r => ({
  value: r.id,
  label: r.openUserName ? `${registerLabel(r)} · caixa de ${r.openUserName}` : registerLabel(r),
  disabled: !!r.openUserName,
})))
const registerId = ref<number | undefined>(undefined)
// Sugere o primeiro balcão livre.
watch(activeRegisters, (list) => {
  if (registerId.value && list.some(r => r.id === registerId.value && !r.openUserName)) return
  registerId.value = list.find(r => !r.openUserName)?.id
}, { immediate: true })
async function openCash() {
  if (activeRegisters.value.length && !registerId.value) return void toast.add({ title: 'Escolha o balcão', color: 'error' })
  busy.value = true
  const { error } = await api.POST('/cash/open', { body: { openingAmount: (opening.value ?? 0).toFixed(2), registerId: registerId.value } })
  busy.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  toast.add({ title: 'Caixa aberto', color: 'success' })
  await Promise.all([refresh(), refreshHistory(), refreshRegisters()])
}

// --- Sangria e suprimento ---------------------------------------------------------------
const moveOpen = ref(false)
const move = reactive({ kind: 'withdrawal' as 'withdrawal' | 'supply', amount: null as number | null, reason: '' })
const moveError = ref('')
function startMove(kind: 'withdrawal' | 'supply') {
  Object.assign(move, { kind, amount: null, reason: '' })
  moveError.value = ''
  moveOpen.value = true
}
async function saveMove() {
  const s = current.value
  if (!s) return
  if (!move.amount || move.amount <= 0) return void (moveError.value = 'Informe o valor')
  if (move.reason.trim().length < 3) return void (moveError.value = 'Diga o motivo')
  busy.value = true
  const { error } = await api.POST('/cash/{id}/movements', {
    params: { path: { id: s.id } },
    body: { kind: move.kind, amount: move.amount.toFixed(2), reason: move.reason.trim() },
  })
  busy.value = false
  if (error) return void (moveError.value = apiErrorMessage(error))
  moveOpen.value = false
  toast.add({ title: move.kind === 'withdrawal' ? 'Sangria registrada' : 'Suprimento registrado', color: 'success' })
  refresh()
}

// --- Fechar -----------------------------------------------------------------------------
const closeOpen = ref(false)
const counted = ref<number | null>(null)
const closeNotes = ref('')
const closeError = ref('')
const diff = computed(() => counted.value == null || !current.value ? null : counted.value - Number(current.value.expectedCash))
function startClose() {
  counted.value = null
  closeNotes.value = ''
  closeError.value = ''
  closeOpen.value = true
}
async function closeCash() {
  const s = current.value
  if (!s || counted.value == null) return void (closeError.value = 'Informe quanto tem na gaveta')
  busy.value = true
  const { error } = await api.POST('/cash/{id}/close', {
    params: { path: { id: s.id } },
    body: { countedAmount: counted.value.toFixed(2), notes: closeNotes.value.trim() || undefined, version: s.version },
  })
  busy.value = false
  if (error) return void (closeError.value = apiErrorMessage(error))
  closeOpen.value = false
  toast.add({ title: 'Caixa fechado', color: 'success' })
  await Promise.all([refresh(), refreshHistory(), refreshRegisters()])
}

// --- Caixas anteriores ------------------------------------------------------------------
const detailOpen = ref(false)
const detail = ref<CashSession | null>(null)
async function openDetail(id: number) {
  const { data } = await api.GET('/cash/sessions/{id}', { params: { path: { id } } })
  if (!data) return
  detail.value = data as CashSession
  detailOpen.value = true
}
onMounted(() => {
  const id = Number(route.query.caixa)
  if (id) openDetail(id)
})
const past = computed(() => (history.value ?? []).filter(s => s.id !== current.value?.id))

// --- Balcões (financeiro e gerente) ------------------------------------------------------
const regOpen = ref(false)
const regName = ref('')
const regUnit = ref<number | undefined>(undefined)
watch(regOpen, (v) => { if (v) regUnit.value = boxes.current.value ?? undefined })
const regError = ref('')
const editing = ref<{ id: number, name: string } | null>(null)
async function addRegister() {
  regError.value = ''
  if (!regName.value.trim()) return void (regError.value = 'Informe o nome')
  busy.value = true
  const { error } = await api.POST('/cash/registers', { body: { name: regName.value.trim(), unitId: regUnit.value ?? undefined } })
  busy.value = false
  if (error) return void (regError.value = apiErrorMessage(error))
  regName.value = ''
  refreshRegisters()
}
async function saveRegister(r: CashRegister, patch: { name?: string, active?: boolean }) {
  regError.value = ''
  const name = (patch.name ?? r.name).trim()
  if (!name) return void (regError.value = 'Informe o nome')
  busy.value = true
  const { error } = await api.PUT('/cash/registers/{id}', {
    params: { path: { id: r.id } },
    body: { name, active: patch.active ?? r.active, version: r.version },
  })
  busy.value = false
  if (error) return void (regError.value = apiErrorMessage(error))
  editing.value = null
  refreshRegisters()
}
</script>

<template>
  <UDashboardPanel id="cash">
    <template #header>
      <AppNavbar>
        <template #right>
          <template v-if="auth.can('receivables.edit')">
            <UButton label="Balcões" icon="i-lucide-store" color="neutral" variant="ghost" class="hidden sm:inline-flex" data-testid="cash-registers" @click="regOpen = true" />
            <UButton icon="i-lucide-store" color="neutral" variant="ghost" class="sm:hidden" aria-label="Balcões" @click="regOpen = true" />
          </template>
          <template v-if="current">
            <UButton label="Sangria" icon="i-lucide-arrow-up-from-line" color="neutral" variant="outline" class="hidden sm:inline-flex" @click="startMove('withdrawal')" />
            <UButton label="Fechar caixa" icon="i-lucide-lock" data-testid="close-cash" @click="startClose" />
          </template>
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-6">
        <UPageCard v-if="!current" title="Seu caixa está fechado" description="Abra com o troco que está na gaveta para receber em dinheiro." variant="subtle">
          <div class="flex flex-col gap-3 sm:flex-row sm:items-end">
            <UFormField v-if="activeRegisters.length" label="Balcão">
              <USelect v-model="registerId" :items="registerItems" placeholder="Escolha" class="w-full sm:w-64" data-testid="cash-register" />
            </UFormField>
            <UFormField label="Troco">
              <MoneyInput v-model="opening" class="w-48" aria-label="Troco" />
            </UFormField>
            <UButton label="Abrir caixa" icon="i-lucide-lock-open" :loading="busy" data-testid="open-cash" @click="openCash" />
          </div>
        </UPageCard>

        <template v-else>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <p class="text-sm text-muted">
              <span v-if="current.registerName" class="font-medium text-highlighted">{{ current.registerName }}</span><template v-if="current.registerName"> · </template>
              Caixa de <span class="font-medium text-highlighted">{{ current.userName }}</span>, aberto em {{ when(current.openedAt) }}
            </p>
            <div class="flex gap-2">
              <UButton label="Sangria" icon="i-lucide-arrow-up-from-line" size="sm" color="neutral" variant="outline" class="sm:hidden" @click="startMove('withdrawal')" />
              <UButton label="Suprimento" icon="i-lucide-arrow-down-to-line" size="sm" color="neutral" variant="outline" @click="startMove('supply')" />
            </div>
          </div>
          <FinanceCashSessionView :session="current" />
        </template>

        <div v-if="past.length">
          <p class="mb-2 font-semibold text-highlighted">
            {{ auth.can('receivables.view') ? 'Caixas' : 'Seus caixas anteriores' }}
          </p>
          <ul class="divide-y divide-default rounded-xl border border-default bg-default">
            <li v-for="s in past" :key="s.id">
              <button type="button" class="flex w-full flex-wrap items-center justify-between gap-x-4 gap-y-1 px-3 py-2 text-left hover:bg-elevated/40" data-testid="cash-history-row" @click="openDetail(s.id)">
                <span class="text-sm">
                  <span class="font-medium text-highlighted">{{ s.userName }}</span><template v-if="s.registerName"> · {{ s.registerName }}</template> · {{ when(s.openedAt) }}<template v-if="s.closedAt"> → {{ when(s.closedAt) }}</template>
                </span>
                <span class="flex items-center gap-2 text-sm">
                  <span class="text-muted">recebido {{ money(s.received) }}</span>
                  <UBadge v-if="!s.closedAt" label="Aberto" color="primary" variant="subtle" />
                  <UBadge
                    v-else-if="s.difference != null"
                    :label="Number(s.difference) === 0 ? 'Bateu' : `${Number(s.difference) < 0 ? 'Faltou' : 'Sobrou'} ${money(Math.abs(Number(s.difference)))}`"
                    :color="Number(s.difference) === 0 ? 'success' : Number(s.difference) < 0 ? 'error' : 'warning'"
                    variant="subtle"
                  />
                </span>
              </button>
            </li>
          </ul>
        </div>
      </div>

      <UModal v-model:open="moveOpen" :title="cashMovementLabels[move.kind]" :description="move.kind === 'withdrawal' ? 'Dinheiro que sai da gaveta (ex.: pagar frete, levar ao cofre)' : 'Dinheiro que entra na gaveta (ex.: mais troco)'">
        <template #body>
          <div class="space-y-3">
            <UFormField label="Valor">
              <MoneyInput v-model="move.amount" class="w-full" aria-label="Valor da movimentação" />
            </UFormField>
            <UFormField label="Motivo">
              <UInput v-model="move.reason" class="w-full" aria-label="Motivo" />
            </UFormField>
            <UAlert v-if="moveError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="moveError" />
          </div>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="moveOpen = false" />
            <UButton label="Registrar" icon="i-lucide-check" :loading="busy" @click="saveMove" />
          </div>
        </template>
      </UModal>

      <UModal v-model:open="closeOpen" title="Fechar caixa" description="Conte o dinheiro da gaveta e informe o total.">
        <template #body>
          <div class="space-y-3">
            <p class="text-sm">
              Devia ter na gaveta: <span class="font-semibold text-highlighted">{{ current ? money(current.expectedCash) : '' }}</span>
            </p>
            <UFormField label="Contado">
              <MoneyInput v-model="counted" class="w-full" aria-label="Valor contado" />
            </UFormField>
            <p v-if="diff != null" class="text-sm font-medium" :class="Math.abs(diff) < 0.005 ? 'text-success' : diff < 0 ? 'text-error' : 'text-warning'" data-testid="close-diff">
              {{ Math.abs(diff) < 0.005 ? 'Bateu' : diff < 0 ? `Falta ${money(-diff)}` : `Sobra ${money(diff)}` }}
            </p>
            <UFormField label="Observações">
              <UInput v-model="closeNotes" class="w-full" />
            </UFormField>
            <UAlert v-if="closeError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="closeError" />
          </div>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="closeOpen = false" />
            <UButton label="Fechar caixa" icon="i-lucide-lock" :loading="busy" data-testid="confirm-close-cash" @click="closeCash" />
          </div>
        </template>
      </UModal>

      <UModal v-model:open="regOpen" title="Balcões" description="Cada balcão tem no máximo um caixa aberto por vez. Desativado, some da escolha ao abrir o caixa.">
        <template #body>
          <div class="space-y-3">
            <ul class="divide-y divide-default rounded-lg border border-default">
              <li v-for="r in registers ?? []" :key="r.id" class="flex flex-wrap items-center gap-2 px-3 py-2" data-testid="cash-register-row">
                <template v-if="editing?.id === r.id">
                  <UInput v-model="editing.name" size="sm" class="min-w-0 flex-1" aria-label="Nome do balcão" @keydown.enter.prevent="saveRegister(r, { name: editing.name })" />
                  <UButton icon="i-lucide-check" size="sm" aria-label="Salvar" :loading="busy" @click="saveRegister(r, { name: editing.name })" />
                  <UButton icon="i-lucide-x" size="sm" color="neutral" variant="ghost" aria-label="Cancelar" @click="editing = null" />
                </template>
                <template v-else>
                  <span class="min-w-0 flex-1 text-sm" :class="r.active ? 'font-medium text-highlighted' : 'text-muted line-through'">{{ r.name }}<span v-if="boxes.multi.value" class="font-normal text-muted"> · {{ r.unitName }}</span></span>
                  <UBadge v-if="r.openUserName" :label="`Caixa de ${r.openUserName}`" color="primary" variant="subtle" size="sm" />
                  <UButton icon="i-lucide-pencil" size="sm" color="neutral" variant="ghost" aria-label="Renomear" @click="editing = { id: r.id, name: r.name }" />
                  <UButton :label="r.active ? 'Desativar' : 'Ativar'" size="sm" color="neutral" variant="outline" :disabled="!!r.openUserName" @click="saveRegister(r, { active: !r.active })" />
                </template>
              </li>
            </ul>
            <div class="flex flex-wrap gap-2">
              <USelect v-if="boxes.multi.value" v-model="regUnit" :items="boxes.items()" class="w-full sm:w-40" aria-label="Box do novo balcão" data-testid="cash-register-unit" />
              <UInput v-model="regName" placeholder="Novo balcão" class="min-w-0 flex-1" maxlength="60" aria-label="Nome do novo balcão" @keydown.enter.prevent="addRegister" />
              <UButton label="Adicionar" icon="i-lucide-plus" :loading="busy" @click="addRegister" />
            </div>
            <UAlert v-if="regError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="regError" />
          </div>
        </template>
      </UModal>

      <USlideover v-model:open="detailOpen" :title="detail ? `Caixa de ${detail.userName}${detail.registerName ? ` · ${detail.registerName}` : ''}` : 'Caixa'" :ui="{ content: 'sm:max-w-xl' }">
        <template #body>
          <FinanceCashSessionView v-if="detail" :session="detail" />
        </template>
      </USlideover>
    </template>
  </UDashboardPanel>
</template>
