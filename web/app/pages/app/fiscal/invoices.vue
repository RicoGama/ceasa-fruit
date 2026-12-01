<script setup lang="ts">
import type { InvoiceSummary } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'invoices.view' })
useHead({ title: 'Notas fiscais · CEASA Fruit' })

// As notas das vendas, as mais novas primeiro. A nota nasce da venda
// ("Gerar nota" no detalhe da venda); aqui se acompanha o que falta para
// emitir. ?nota=ID abre a nota (atalho do histórico de alterações).

const api = useApi()
const route = useRoute()
const router = useRouter()

type Filter = 'draft' | 'authorized' | 'rejected' | 'cancelled' | 'all'
const status = ref<Filter>('draft')
const { data, refresh, pending } = await useAsyncData('invoices', async () => {
  const { data } = await api.GET('/invoices', { params: { query: { status: status.value === 'all' ? undefined : status.value } } })
  return (data?.items ?? []) as InvoiceSummary[]
}, { watch: [status] })
useLiveRefresh('invoices', refresh)

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

const panelOpen = ref(false)
const invoiceId = ref<number | null>(null)
function openInvoice(id: number) {
  invoiceId.value = id
  panelOpen.value = true
}
watch(() => route.query.nota, (v) => { if (Number(v)) openInvoice(Number(v)) }, { immediate: true })
watch(panelOpen, (v) => { if (!v && route.query.nota) router.replace({ query: { ...route.query, nota: undefined } }) })

const saleOpen = ref(false)
const saleId = ref<number | null>(null)
function openSale(id: number) {
  saleId.value = id
  saleOpen.value = true
}
</script>

<template>
  <UDashboardPanel id="invoices">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-4">
        <UAlert
          color="info"
          variant="subtle"
          icon="i-lucide-info"
          title="Transmissão à SEFAZ em construção"
          description="Por enquanto a nota é montada e conferida (CFOP, CST, impostos e o que falta no cadastro). Assinar e transmitir entra nas próximas partes."
        />
        <UPageCard>
          <UTabs
            v-model="status"
            :items="[{ label: 'Rascunhos', value: 'draft' }, { label: 'Autorizadas', value: 'authorized' }, { label: 'Rejeitadas', value: 'rejected' }, { label: 'Canceladas', value: 'cancelled' }, { label: 'Todas', value: 'all' }]"
            :content="false"
            size="sm"
            class="w-full overflow-x-auto sm:w-fit"
          />
          <ul v-if="data?.length" class="mt-3 divide-y divide-default">
            <li v-for="n in data" :key="n.id" class="flex flex-wrap items-center gap-x-4 gap-y-1 py-3" data-testid="invoice-row">
              <div class="w-20 shrink-0">
                <p class="text-sm font-medium text-highlighted">
                  {{ invoiceModelLabels[n.model] }}
                </p>
                <p class="text-xs text-muted">
                  {{ n.number ? `nº ${n.number}` : `série ${n.series}` }}
                </p>
              </div>
              <div class="min-w-0 flex-1">
                <p class="truncate font-medium text-highlighted">
                  {{ n.recipient ?? 'Consumidor (sem identificação)' }}
                </p>
                <p class="truncate text-xs text-muted">
                  <button type="button" class="underline-offset-2 hover:underline" @click="openSale(n.saleId)">
                    venda nº {{ n.saleNumber }}
                  </button>
                  · {{ formatDateTime(n.createdAt) }}
                  <template v-if="n.environment === 'homologation'">
                    · homologação
                  </template>
                </p>
              </div>
              <div class="flex items-center gap-3">
                <UBadge v-if="n.status === 'draft' && n.issueCount" color="error" variant="subtle" :label="n.issueCount === 1 ? '1 pendência' : `${n.issueCount} pendências`" />
                <UBadge v-else :label="invoiceStatusLabels[n.status]" :color="invoiceStatusColors[n.status]" variant="subtle" />
                <span class="w-28 text-right font-semibold text-highlighted">{{ money(n.total) }}</span>
                <UButton label="Abrir" size="sm" color="neutral" variant="outline" data-testid="invoice-open" @click="openInvoice(n.id)" />
              </div>
            </li>
          </ul>
          <p v-else-if="!pending" class="mt-6 text-center text-sm text-muted">
            Nenhuma nota. Gere a nota no detalhe da venda.
          </p>
        </UPageCard>
      </div>

      <FiscalInvoicePanel v-model:open="panelOpen" :invoice-id="invoiceId" @changed="refresh()" />
      <SalesSaleDetailPanel v-model:open="saleOpen" :sale-id="saleId" :can-edit="false" />
    </template>
  </UDashboardPanel>
</template>
