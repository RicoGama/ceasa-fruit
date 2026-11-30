<script setup lang="ts">
import type { SaleDetail } from '~/types'

// Detalhe de uma venda: itens, pagamento e os botões do que pode acontecer
// agora (a API diz quais em `actions`).
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ saleId: number | null, canEdit: boolean }>()

const api = useApi()
const toast = useToast()

const sale = ref<SaleDetail | null>(null)
async function load() {
  if (!props.saleId) return
  const { data } = await api.GET('/sales/{id}', { params: { path: { id: props.saleId } } })
  sale.value = (data ?? null) as SaleDetail | null
}
watch(() => [open.value, props.saleId], () => { if (open.value) load() }, { immediate: true })
useRealtime('sales', (ev) => { if (open.value && ev.id === props.saleId) load() })

const money = (s: string) => Number(s).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
const qty = (s: string) => Number(s).toLocaleString('pt-BR', { maximumFractionDigits: 3 })
const date = (s: string) => formatDate(`${s}T12:00:00`)

// --- Ações ------------------------------------------------------------------------------
const cancelling = ref(false)
const reason = ref('')
const busy = ref(false)
const actionError = ref('')

async function run(action: 'separate' | 'deliver' | 'cancel') {
  const v = sale.value
  if (!v) return
  if (action === 'cancel' && !cancelling.value) {
    cancelling.value = true
    reason.value = ''
    actionError.value = ''
    return
  }
  busy.value = true
  actionError.value = ''
  const { data, error } = await api.POST('/sales/{id}/status', {
    params: { path: { id: v.id } },
    body: { action, reason: action === 'cancel' ? reason.value.trim() || undefined : undefined, version: v.version },
  })
  busy.value = false
  if (error) {
    actionError.value = apiErrorMessage(error)
    return
  }
  sale.value = data as SaleDetail
  cancelling.value = false
  toast.add({ title: `Venda nº ${v.number}: ${saleStatusLabels[sale.value.status].toLowerCase()}`, color: 'success' })
}
watch(open, () => { cancelling.value = false; actionError.value = '' })
</script>

<template>
  <USlideover v-model:open="open" :title="sale ? `Venda nº ${sale.number}` : 'Venda'" :ui="{ content: 'sm:max-w-xl' }">
    <template #body>
      <div v-if="sale" class="space-y-5" data-testid="sale-detail">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <p class="text-2xl font-bold text-highlighted">
              {{ money(sale.total) }}
            </p>
            <p class="text-sm text-muted">
              {{ saleChannelLabels[sale.channel] }} · {{ formatDate(sale.soldAt) }}
              <template v-if="sale.salesperson">
                · {{ sale.salesperson }}
              </template>
            </p>
          </div>
          <UBadge :label="saleStatusLabels[sale.status]" :color="saleStatusColors[sale.status]" variant="subtle" size="lg" data-testid="sale-status" />
        </div>

        <dl class="grid grid-cols-2 gap-3 text-sm">
          <div class="col-span-2">
            <dt class="text-muted">
              Cliente
            </dt>
            <dd class="font-medium text-highlighted">
              <template v-if="sale.customer">
                {{ sale.customer.name }}<span v-if="sale.customer.document" class="text-muted"> · {{ formatDocument(sale.customer.document) }}</span>
              </template>
              <template v-else>
                Consumidor no balcão
              </template>
            </dd>
          </div>
          <div>
            <dt class="text-muted">
              {{ deliveryModeLabels[sale.deliveryMode] }}
            </dt>
            <dd class="font-medium text-highlighted">
              {{ sale.deliveryDate ? date(sale.deliveryDate) : '—' }}
            </dd>
          </div>
          <div>
            <dt class="text-muted">
              Condição
            </dt>
            <dd class="font-medium text-highlighted">
              {{ sale.paymentTerm?.name ?? 'À vista' }}
            </dd>
          </div>
          <div v-if="sale.cancelReason" class="col-span-2">
            <dt class="text-muted">
              Motivo do cancelamento
            </dt>
            <dd class="text-error">
              {{ sale.cancelReason }}
            </dd>
          </div>
          <div v-if="sale.notes" class="col-span-2">
            <dt class="text-muted">
              Observações
            </dt>
            <dd>{{ sale.notes }}</dd>
          </div>
        </dl>

        <!-- Ações -->
        <div v-if="canEdit && (sale.actions.length || sale.editable)" class="flex flex-wrap gap-2">
          <UButton
            v-for="a in sale.actions"
            :key="a"
            :label="saleActionLabels[a as keyof typeof saleActionLabels]"
            :color="a === 'cancel' ? 'warning' : 'primary'"
            :variant="a === 'cancel' ? 'outline' : 'solid'"
            size="sm"
            :loading="busy && !cancelling"
            :data-testid="`sale-action-${a}`"
            @click="run(a as 'separate')"
          />
          <UButton v-if="sale.editable" label="Alterar" :to="`/app/sales/${sale.id}`" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" />
          <AuditHistoryButton entity-type="sale" :entity-id="sale.id" :title="`Venda nº ${sale.number}`" />
        </div>
        <div v-if="cancelling" class="space-y-3 rounded-xl border border-default p-3">
          <UFormField label="Por que a venda está sendo cancelada?">
            <UInput v-model="reason" placeholder="Ex.: cliente desistiu" class="w-full" autofocus data-testid="cancel-reason" />
          </UFormField>
          <div class="flex justify-end gap-2">
            <UButton label="Voltar" color="neutral" variant="ghost" size="sm" @click="cancelling = false" />
            <UButton label="Cancelar a venda" color="warning" size="sm" icon="i-lucide-ban" :loading="busy" :disabled="!reason.trim()" data-testid="confirm-cancel" @click="run('cancel')" />
          </div>
        </div>
        <UAlert v-if="actionError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="actionError" />

        <!-- Itens -->
        <div>
          <p class="mb-2 text-sm font-medium text-highlighted">
            Itens
          </p>
          <ul class="divide-y divide-default text-sm">
            <li v-for="(it, i) in sale.items" :key="i" class="flex items-start justify-between gap-3 py-2">
              <div class="min-w-0">
                <p class="font-medium text-highlighted">
                  {{ it.productName }}
                </p>
                <p class="text-xs text-muted">
                  {{ qty(it.quantity) }} {{ it.unitLabel }} × {{ money(it.unitPrice) }}
                  <span v-if="it.listPrice && Number(it.listPrice) !== Number(it.unitPrice)" :class="Number(it.unitPrice) < Number(it.listPrice) ? 'text-warning' : ''">
                    (tabela {{ money(it.listPrice) }})
                  </span>
                  <template v-if="Number(it.discount)">
                    · desconto {{ money(it.discount) }}
                  </template>
                </p>
              </div>
              <span class="shrink-0 font-medium text-highlighted">{{ money(it.total) }}</span>
            </li>
          </ul>
          <dl class="mt-2 space-y-1 border-t border-default pt-2 text-sm">
            <div v-if="Number(sale.discount)" class="flex justify-between">
              <dt class="text-muted">
                Subtotal · desconto
              </dt>
              <dd>{{ money(sale.subtotal) }} · − {{ money(sale.discount) }}</dd>
            </div>
            <div class="flex justify-between font-bold text-highlighted">
              <dt>Total</dt>
              <dd>{{ money(sale.total) }}</dd>
            </div>
          </dl>
        </div>

        <!-- Parcelas -->
        <div v-if="sale.installments.length">
          <p class="mb-2 text-sm font-medium text-highlighted">
            Pagamento
          </p>
          <ul class="divide-y divide-default text-sm">
            <li v-for="p in sale.installments" :key="p.number" class="flex justify-between gap-3 py-1.5">
              <span class="text-muted">{{ sale.installments.length > 1 ? `${p.number}ª` : 'Única' }} · {{ date(p.dueDate) }} · {{ paymentMethodLabels[p.method] }}</span>
              <span class="font-medium text-highlighted">{{ money(p.amount) }}</span>
            </li>
          </ul>
        </div>
      </div>
    </template>
  </USlideover>
</template>
