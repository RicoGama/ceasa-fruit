<script setup lang="ts">
import type { PickingLine, SaleDetail } from '~/types'

// Separar (ou entregar direto) uma venda: a lista de separação diz de que
// pilha tirar cada item (a cor do dia do lote que vence primeiro). Lendo a
// etiqueta de outra pilha, a baixa sai do lote lido. Confirmar dá a baixa.
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ sale: SaleDetail | null, action: 'separate' | 'deliver' }>()
const emit = defineEmits<{ done: [SaleDetail] }>()

const api = useApi()
const toast = useToast()
const lines = ref<PickingLine[]>([])
const picks = reactive<Record<number, number>>({}) // item → lote lido (0 = automático)
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const scan = ref('')

watch(open, async (o) => {
  if (!o || !props.sale) return
  error.value = ''
  for (const k of Object.keys(picks)) delete picks[Number(k)]
  loading.value = true
  const { data } = await api.GET('/sales/{id}/picking', { params: { path: { id: props.sale.id } } })
  lines.value = (data?.lines ?? []) as PickingLine[]
  for (const l of lines.value) picks[l.saleItemId] = 0
  loading.value = false
})

const unit = (u: string) => stockUnitShort[u as keyof typeof stockUnitShort] ?? u
const qty = (s: string, u: string) => `${Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })} ${unit(u)}`
const optionItems = (l: PickingLine) => [
  { value: 0, label: 'Automático (vence primeiro)' },
  ...l.options.map(o => ({ value: o.lotId, label: `${o.code} · ${weekdayLabels[o.weekday as keyof typeof weekdayLabels]} · ${o.location} · ${qty(o.quantity, l.stockUnit)}` })),
]
const pickedLot = (l: PickingLine) => l.options.find(o => o.lotId === picks[l.saleItemId])

// Leitura da etiqueta (leitor ou digitado): vai para o item do mesmo produto.
function readLabel() {
  const code = scan.value.trim().toUpperCase()
  scan.value = ''
  if (!code) return
  for (const l of lines.value) {
    const o = l.options.find(x => x.code === code)
    if (o) {
      picks[l.saleItemId] = o.lotId
      toast.add({ title: `${code} → ${l.productName}`, color: 'success', duration: 1500 })
      return
    }
  }
  toast.add({ title: `${code} não serve para nenhum item desta venda`, description: 'É de outro produto, está sem saldo ou é da outra linha (Select × convencional).', color: 'warning' })
}

const shortTotal = computed(() => lines.value.filter(l => Number(l.shortfall) > 0))

async function confirm() {
  const s = props.sale
  if (!s) return
  saving.value = true
  error.value = ''
  const { data, error: err } = await api.POST('/sales/{id}/status', {
    params: { path: { id: s.id } },
    body: {
      action: props.action,
      version: s.version,
      picks: Object.entries(picks).filter(([, lot]) => lot).map(([item, lot]) => ({ saleItemId: Number(item), lotId: lot! })),
    },
  })
  saving.value = false
  if (err) return void (error.value = apiErrorMessage(err))
  open.value = false
  emit('done', data as SaleDetail)
}
</script>

<template>
  <UModal
    v-model:open="open"
    :title="action === 'separate' ? `Separar a venda nº ${sale?.number}` : `Entregar a venda nº ${sale?.number}`"
    description="O estoque sai destes lotes ao confirmar."
    :ui="{ content: 'sm:max-w-2xl' }"
  >
    <template #body>
      <div class="space-y-4" data-testid="separate-dialog">
        <form @submit.prevent="readLabel">
          <UInput v-model="scan" icon="i-lucide-scan-line" placeholder="Ler a etiqueta da pilha (L123)" class="w-full" autofocus aria-label="Ler etiqueta" data-testid="separate-scan" />
        </form>
        <p v-if="loading" class="text-sm text-muted">
          Montando a lista de separação...
        </p>
        <ul class="space-y-3">
          <li v-for="l in lines" :key="l.saleItemId" class="rounded-xl border border-default p-3" data-testid="separate-line">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <p class="font-medium text-highlighted">
                {{ l.productName }}
                <UBadge v-if="l.line === 'select'" label="Faisão Select · só lote Select" color="success" variant="subtle" size="sm" class="ml-1 align-middle" />
              </p>
              <p class="text-sm text-muted">
                {{ Number(l.quantity).toLocaleString('pt-BR') }} {{ l.unitLabel }}<template v-if="l.stockQuantity && l.unitLabel !== unit(l.stockUnit)">
                  = {{ qty(l.stockQuantity, l.stockUnit) }}
                </template>
              </p>
            </div>
            <template v-if="l.stockQuantity">
              <!-- Lote lido: sai dele primeiro -->
              <div v-if="pickedLot(l)" class="mt-2 flex flex-wrap items-center gap-2 text-sm">
                <UIcon name="i-lucide-scan-line" class="size-4 text-primary" />
                <span class="font-medium text-highlighted">{{ pickedLot(l)!.code }}</span>
                <StockWeekdayChip :weekday="pickedLot(l)!.weekday" />
                <span class="text-muted">{{ pickedLot(l)!.location }} · lido na etiqueta</span>
              </div>
              <!-- Sugestão: o que vence primeiro -->
              <ul v-else-if="l.plan.length" class="mt-2 space-y-1 text-sm">
                <li v-for="p in l.plan" :key="p.lotId" class="flex flex-wrap items-center gap-2">
                  <span>Pegue {{ qty(p.quantity, l.stockUnit) }} da pilha</span>
                  <StockWeekdayChip :weekday="p.weekday" />
                  <span class="font-medium text-highlighted">{{ p.code }}</span>
                  <span class="text-muted">· {{ p.location }} · {{ p.supplier }}</span>
                  <UBadge v-if="p.state !== 'ok'" :label="lotStateLabels[p.state]" :color="lotStateColors[p.state]" variant="subtle" size="sm" />
                  <UBadge v-if="p.priority" label="Sai antes" color="info" variant="subtle" size="sm" icon="i-lucide-arrow-up-circle" :title="p.priority" />
                </li>
              </ul>
              <UAlert v-if="Number(l.shortfall) > 0" class="mt-2" color="warning" variant="subtle" icon="i-lucide-package-x" :title="`Faltam ${qty(l.shortfall, l.stockUnit)} no estoque`" description="A venda sai assim mesmo; a diferença fica registrada." />
              <USelect v-if="l.options.length > 1" v-model="picks[l.saleItemId]" :items="optionItems(l)" size="sm" class="mt-2 w-full" aria-label="Lote" />
            </template>
            <p v-else class="mt-1 text-sm text-muted">
              Embalagem de quantidade variável: sem baixa automática.
            </p>
          </li>
        </ul>
        <UAlert v-if="shortTotal.length" color="warning" variant="outline" icon="i-lucide-triangle-alert" :title="`${shortTotal.length} ${shortTotal.length === 1 ? 'item sai' : 'itens saem'} sem estoque suficiente`" />
        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      </div>
    </template>
    <template #footer>
      <div class="flex w-full justify-end gap-2">
        <UButton label="Voltar" color="neutral" variant="ghost" @click="open = false" />
        <UButton :label="action === 'separate' ? 'Confirmar separação' : 'Confirmar entrega'" icon="i-lucide-check" :loading="saving" data-testid="confirm-separate" @click="confirm" />
      </div>
    </template>
  </UModal>
</template>
