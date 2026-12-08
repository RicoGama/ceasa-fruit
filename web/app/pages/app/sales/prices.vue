<script setup lang="ts">
import type { DailyPriceRow } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Preço do dia · CEASA Fruit' })

// Preço do dia (api/internal/price): o preço de cada produto em cada forma de
// vender. Muda todo dia; quando um dia não tem preço, as vendas usam o do
// último dia que teve. Só muda quem tem prices.edit. Produto elegível à
// Faisão Select tem um segundo preço, o da linha Select.

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('prices.edit'))

const today = new Date().toLocaleDateString('sv-SE')
const date = ref(today)
const search = ref('')

const { data, refresh, pending } = await useAsyncData('daily-prices', async () => {
  const { data } = await api.GET('/prices/daily', { params: { query: { date: date.value } } })
  return (data?.rows ?? []) as DailyPriceRow[]
}, { watch: [date] })

type Line = 'conventional' | 'select'
const rowKey = (r: DailyPriceRow) => `${r.productId}/${r.unitKind}/${r.packagingId ?? ''}`
const selKey = (r: DailyPriceRow) => `select:${rowKey(r)}`
const edits = reactive<Record<string, number | null>>({})
function resetEdits() {
  for (const k of Object.keys(edits)) delete edits[k]
  for (const r of data.value ?? []) {
    edits[rowKey(r)] = r.price != null ? Number(r.price) : null
    if (r.selectEligible) edits[selKey(r)] = r.selectPrice != null ? Number(r.selectPrice) : null
  }
}
watch(data, resetEdits, { immediate: true })

// O que mudou: cada linha (convencional e Select) conta à parte.
const changed = computed(() => {
  const out: { r: DailyPriceRow, line: Line, key: string }[] = []
  for (const r of data.value ?? []) {
    const was = r.price != null ? Number(r.price) : null
    if ((edits[rowKey(r)] ?? null) !== was) out.push({ r, line: 'conventional', key: rowKey(r) })
    if (r.selectEligible) {
      const wasSel = r.selectPrice != null ? Number(r.selectPrice) : null
      if ((edits[selKey(r)] ?? null) !== wasSel) out.push({ r, line: 'select', key: selKey(r) })
    }
  }
  return out
})
const dirty = computed(() => changed.value.length > 0)

// Alguém publicou preço em outro aparelho: atualiza, a não ser que haja
// alteração não salva aqui (aí avisa).
const remoteChanged = ref(false)
useRealtime('daily_prices', () => {
  if (dirty.value) remoteChanged.value = true
  else refresh()
})
async function reload() {
  remoteChanged.value = false
  await refresh()
}

// Agrupa as formas de vender por produto, com a busca.
const groups = computed(() => {
  const term = search.value.trim().toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
  const out: { productId: number, name: string, rows: DailyPriceRow[] }[] = []
  for (const r of data.value ?? []) {
    const name = r.productName.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
    if (term && !name.includes(term)) continue
    const last = out.at(-1)
    if (last?.productId === r.productId) last.rows.push(r)
    else out.push({ productId: r.productId, name: r.productName, rows: [r] })
  }
  return out
})
const published = computed(() => (data.value ?? []).filter(r => r.price != null).length)

const money = (s: string | number) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const shortDate = (s: string) => new Date(`${s}T12:00:00`).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' })
function variation(r: DailyPriceRow, line: Line = 'conventional') {
  const now = edits[line === 'select' ? selKey(r) : rowKey(r)]
  const last = line === 'select' ? r.selectLastPrice : r.lastPrice
  if (now == null || last == null || Number(last) === 0) return null
  const pct = (now / Number(last) - 1) * 100
  if (Math.abs(pct) < 0.05) return null
  return { pct, label: `${pct > 0 ? '+' : ''}${pct.toLocaleString('pt-BR', { maximumFractionDigits: 1 })}%` }
}

const unitText = (r: DailyPriceRow) => r.unitKind === 'kg' ? 'Quilo (kg)' : r.unitLabel.charAt(0).toUpperCase() + r.unitLabel.slice(1)
// "antes: R$ 95,00 (29/11) · Maria"
function rowNote(r: DailyPriceRow) {
  const parts: string[] = []
  if (r.lastPrice) parts.push(`antes: ${money(r.lastPrice)} (${shortDate(r.lastDate!)})`)
  if (r.selectLastPrice) parts.push(`Select antes: ${money(r.selectLastPrice)}`)
  if (r.updatedBy) parts.push(`publicado por ${r.updatedBy}`)
  return parts.join(' · ')
}

// "Repetir o último preço": preenche o que está vazio.
function copyLast() {
  let n = 0
  for (const r of data.value ?? []) {
    const k = rowKey(r)
    if (edits[k] == null && r.lastPrice != null) {
      edits[k] = Number(r.lastPrice)
      n++
    }
    if (r.selectEligible && edits[selKey(r)] == null && r.selectLastPrice != null) {
      edits[selKey(r)] = Number(r.selectLastPrice)
      n++
    }
  }
  toast.add({ title: n ? `${n} ${n === 1 ? 'preço repetido' : 'preços repetidos'} do último dia` : 'Nada para repetir', color: n ? 'info' : 'neutral' })
}

const saving = ref(false)
async function save() {
  saving.value = true
  const { data: res, error } = await api.PUT('/prices/daily', {
    body: {
      date: date.value,
      prices: changed.value.map(({ r, line, key }) => ({
        productId: r.productId,
        unitKind: r.unitKind,
        packagingId: r.packagingId ?? undefined,
        line,
        price: edits[key] == null ? undefined : edits[key]!.toFixed(2),
      })),
    },
  })
  saving.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  const n = changed.value.length
  data.value = (res?.rows ?? []) as DailyPriceRow[]
  remoteChanged.value = false
  toast.add({ title: `${n} ${n === 1 ? 'preço publicado' : 'preços publicados'}`, color: 'success' })
}

// Trocar de dia com alteração não salva: confirma.
const confirm = useConfirm()
async function changeDay(d: string) {
  if (dirty.value && !await confirm({
    title: 'Descartar os preços não salvos?',
    description: 'Você mudou preços que ainda não foram publicados.',
    confirmLabel: 'Descartar',
    color: 'warning',
  })) return
  date.value = d
}
useUnsavedChangesGuard(() => dirty.value && !saving.value)
</script>

<template>
  <UDashboardPanel id="daily-prices">
    <template #header>
      <AppNavbar>
        <template #right>
          <UBadge v-if="dirty" :label="`${changed.length} não ${changed.length === 1 ? 'salvo' : 'salvos'}`" color="warning" variant="subtle" class="hidden sm:inline-flex" />
          <UButton v-if="canEdit" label="Publicar" icon="i-lucide-check" :loading="saving" :disabled="!dirty" data-testid="publish-prices" @click="save" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-4">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
          <UInput :model-value="date" type="date" class="w-full sm:w-44" aria-label="Dia" data-testid="price-date" @update:model-value="changeDay(String($event))" />
          <UInput v-model="search" icon="i-lucide-search" placeholder="Buscar produto" class="w-full sm:max-w-xs" :loading="pending" />
          <UButton v-if="canEdit" label="Repetir o último preço" icon="i-lucide-copy" color="neutral" variant="outline" data-testid="copy-last" @click="copyLast" />
        </div>
        <p class="text-sm text-muted">
          {{ published }} de {{ data?.length ?? 0 }} preços publicados para {{ date === today ? 'hoje' : formatDate(`${date}T12:00:00`) }}.
          Sem preço no dia, a venda usa o do último dia que teve.
        </p>
        <UAlert
          v-if="remoteChanged"
          color="warning"
          variant="subtle"
          icon="i-lucide-refresh-cw"
          title="Outra pessoa publicou preços deste dia"
          :actions="[{ label: 'Recarregar (descarta o que não foi salvo)', color: 'warning', variant: 'outline', onClick: reload }]"
        />

        <UPageCard v-for="g in groups" :key="g.productId" variant="subtle" :ui="{ container: 'p-3 sm:p-4 gap-y-2' }" data-testid="price-product">
          <p class="font-semibold text-highlighted">
            {{ g.name }}
          </p>
          <ul class="divide-y divide-default">
            <li v-for="r in g.rows" :key="rowKey(r)" class="flex flex-wrap items-center gap-x-3 gap-y-1 py-2" data-testid="price-row">
              <span class="w-28 shrink-0 text-sm text-default">{{ unitText(r) }}</span>
              <MoneyInput
                v-model="edits[rowKey(r)]"
                :disabled="!canEdit"
                placeholder="Sem preço"
                class="w-40"
                :aria-label="`Preço de ${g.name} por ${r.unitLabel}`"
              />
              <span v-if="variation(r)" class="text-xs font-medium" :class="variation(r)!.pct > 0 ? 'text-error' : 'text-success'">
                {{ variation(r)!.label }}
              </span>
              <template v-if="r.selectEligible">
                <UBadge label="Select" color="success" variant="subtle" size="sm" class="ml-0 sm:ml-2" />
                <MoneyInput
                  v-model="edits[selKey(r)]"
                  :disabled="!canEdit"
                  placeholder="Sem preço"
                  class="w-40"
                  :aria-label="`Preço Faisão Select de ${g.name} por ${r.unitLabel}`"
                  data-testid="select-price"
                />
                <span v-if="variation(r, 'select')" class="text-xs font-medium" :class="variation(r, 'select')!.pct > 0 ? 'text-error' : 'text-success'">
                  {{ variation(r, 'select')!.label }}
                </span>
              </template>
              <span class="ml-auto text-xs text-muted">{{ rowNote(r) }}</span>
            </li>
          </ul>
        </UPageCard>
        <p v-if="!groups.length && !pending" class="py-6 text-center text-sm text-muted">
          Nenhum produto ativo.
        </p>
      </div>
    </template>
  </UDashboardPanel>
</template>
