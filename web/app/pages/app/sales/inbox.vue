<script setup lang="ts">
import type { InboxOrder } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Caixa de pedidos · CEASA Fruit' })

// Caixa de entrada de pedidos: todo pedido nasce aqui (e-mail do pedidos@,
// site, telefone, balcão, WhatsApp, foto do papel) e é acompanhado até a
// entrega. Quem atende pega o pedido, lança a venda ou descarta.
const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const route = useRoute()
const router = useRouter()
const canEdit = computed(() => auth.can('sales.edit'))
const { counters, reload: reloadCounters } = useInboxCounters()

type Tab = 'open' | 'mine' | 'converted' | 'discarded' | 'all'
const tab = ref<Tab>('open')
const source = ref<keyof typeof inboxSourceLabels | 'all'>('all')
const search = ref('')
const debounced = ref('')
let searchTimer: ReturnType<typeof setTimeout> | undefined
watch(search, (v) => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => { debounced.value = v }, 300)
})
onScopeDispose(() => clearTimeout(searchTimer))
const page = ref(1)
const PAGE = 50
watch([tab, source, debounced], () => { page.value = 1 })

const { data, refresh, pending: loading } = await useAsyncData('inbox-list', async () => {
  const { data } = await api.GET('/inbox', {
    params: {
      query: {
        status: tab.value === 'all' ? undefined : tab.value === 'mine' ? 'open' : tab.value,
        mine: tab.value === 'mine' || undefined,
        source: source.value === 'all' ? undefined : source.value,
        search: debounced.value.trim() || undefined,
        page: page.value,
        pageSize: PAGE,
      },
    },
  })
  return (data ?? { items: [], total: 0 }) as { items: InboxOrder[], total: number }
}, { watch: [tab, source, debounced, page] })
useLiveRefresh(['inbox', 'sales'], refresh)

const sourceItems = computed(() => [
  { value: 'all', label: 'Todos os canais' },
  ...Object.entries(inboxSourceLabels).map(([value, label]) => ({ value, label, icon: inboxSourceIcons[value as keyof typeof inboxSourceIcons] })),
])

function who(o: InboxOrder) {
  if (o.customer) return o.customer.name
  return o.senderName || o.senderEmail || (o.senderPhone ? formatPhone(o.senderPhone) : '') || 'Cliente não identificado'
}

// --- Detalhe (?pedido=ID) ----------------------------------------------------------------------
const panelOpen = ref(false)
const selected = ref<number | null>(null)
function show(id: number) {
  selected.value = id
  panelOpen.value = true
  if (Number(route.query.pedido) !== id) router.replace({ query: { ...route.query, pedido: id } })
}
watch(() => route.query.pedido, (v) => { const n = Number(v); if (n && n !== selected.value) show(n) }, { immediate: true })
watch(panelOpen, (v) => { if (!v && route.query.pedido) router.replace({ query: { ...route.query, pedido: undefined } }) })

// --- Registrar pedido (telefone, balcão, WhatsApp...) ------------------------------------------
const newOpen = ref(false)
async function created(o: InboxOrder, sellNow: boolean) {
  if (sellNow) return navigateTo(`/app/sales/new?pedido=${o.id}`)
  tab.value = 'open'
  await refresh()
  show(o.id)
}

// --- E-mail (pedidos@) -------------------------------------------------------------------------
const mail = computed(() => counters.value.mail)
const checking = ref(false)
async function checkNow() {
  checking.value = true
  const { data, error } = await api.POST('/inbox/mail/check')
  checking.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  await reloadCounters()
  if (data.mail.lastError) return void toast.add({ title: 'Não foi possível ler o e-mail', description: data.mail.lastError, color: 'error' })
  toast.add({ title: data.imported ? `${data.imported} pedido(s) novo(s) por e-mail` : 'Nenhum e-mail novo', color: 'success' })
  await refresh()
}
// "verificado há 2 min" se atualiza sozinho.
const now = ref(new Date())
let clock: ReturnType<typeof setInterval> | undefined
onMounted(() => { clock = setInterval(() => { now.value = new Date() }, 30_000) })
onScopeDispose(() => clearInterval(clock))
const checkedAgo = computed(() => mail.value?.lastSuccessAt ? formatAgo(mail.value.lastSuccessAt, now.value) : null)
</script>

<template>
  <UDashboardPanel id="inbox">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="canEdit" label="Registrar pedido" icon="i-lucide-plus" data-testid="inbox-new" @click="newOpen = true" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-5xl space-y-4">
        <!-- Leitura do pedidos@ -->
        <UAlert
          v-if="mail?.configured && mail.lastError"
          color="error"
          variant="subtle"
          icon="i-lucide-mail-warning"
          :title="`Não foi possível ler ${mail.address}`"
          :description="mail.lastError"
          :actions="canEdit ? [{ label: 'Tentar agora', color: 'error', variant: 'outline', loading: checking, onClick: checkNow }] : []"
          data-testid="inbox-mail-error"
        />
        <div v-else-if="mail?.configured" class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted" data-testid="inbox-mail-status">
          <span class="flex items-center gap-1.5">
            <UIcon name="i-lucide-mail-check" class="size-4 text-success" />
            Pedidos por e-mail: <strong class="font-medium text-highlighted">{{ mail.address }}</strong>
          </span>
          <span v-if="checkedAgo">· verificado {{ checkedAgo }}</span>
          <UButton v-if="canEdit" label="Verificar agora" icon="i-lucide-refresh-cw" size="xs" color="neutral" variant="ghost" :loading="checking" data-testid="inbox-mail-check" @click="checkNow" />
        </div>
        <p v-else-if="mail" class="flex items-center gap-1.5 text-sm text-muted">
          <UIcon name="i-lucide-mail-x" class="size-4" />
          A leitura do e-mail de pedidos ainda não foi configurada no servidor.
        </p>

        <UPageCard :ui="{ container: 'min-w-0' }">
          <div class="flex w-full min-w-0 flex-wrap items-center justify-between gap-3">
            <UTabs
              v-model="tab"
              :items="[
                { label: 'Abertos', value: 'open', badge: counters.new ? { label: String(counters.new), color: 'warning', variant: 'solid' } : undefined },
                { label: 'Comigo', value: 'mine', badge: counters.mine ? { label: String(counters.mine), color: 'info', variant: 'subtle' } : undefined },
                { label: 'Viraram venda', value: 'converted' },
                { label: 'Descartados', value: 'discarded' },
                { label: 'Todos', value: 'all' },
              ]"
              :content="false"
              size="sm"
              :ui="{ root: 'items-start', list: 'w-max min-w-full', trigger: 'shrink-0' }"
              class="w-full min-w-0 overflow-x-auto lg:w-fit"
              data-testid="inbox-tabs"
            />
            <div class="grid w-full min-w-0 grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_12rem] lg:w-auto lg:min-w-[26rem]">
              <UInput v-model="search" icon="i-lucide-search" placeholder="Cliente, assunto ou texto" class="w-full min-w-0" data-testid="inbox-search" />
              <USelect v-model="source" :items="sourceItems" class="w-full min-w-0" data-testid="inbox-source" />
            </div>
          </div>

          <ul v-if="data?.items.length" class="mt-3 w-full min-w-0 divide-y divide-default overflow-hidden" data-testid="inbox-list">
            <li v-for="o in data.items" :key="o.id" class="min-w-0">
              <button
                type="button"
                class="flex w-full min-w-0 items-start gap-3 py-3 text-left"
                :class="o.status === 'new' && 'font-medium'"
                data-testid="inbox-row"
                @click="show(o.id)"
              >
                <span class="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-full" :class="o.status === 'new' ? 'bg-warning/10 text-warning' : 'bg-elevated text-muted'">
                  <UIcon :name="inboxSourceIcons[o.source]" class="size-4" />
                </span>
                <div class="min-w-0 flex-1">
                  <div class="flex items-baseline justify-between gap-2">
                    <p class="truncate text-highlighted">
                      {{ who(o) }}
                    </p>
                    <span class="shrink-0 text-xs text-muted">{{ formatWhen(o.receivedAt) }}</span>
                  </div>
                  <p class="truncate text-sm font-normal text-muted">
                    <template v-if="o.subject">
                      <span class="text-default">{{ o.subject }}</span> ·
                    </template>{{ o.snippet || (o.attachmentCount ? 'Só anexo' : 'Sem texto') }}
                  </p>
                  <div class="mt-1 flex flex-wrap items-center gap-1.5">
                    <UBadge
                      :label="o.status === 'converted' && o.saleNumber ? `Venda nº ${o.saleNumber}` : inboxStatusLabels[o.status]"
                      :color="inboxStatusColors[o.status]"
                      variant="subtle"
                      size="sm"
                    />
                    <UBadge v-if="o.status === 'in_progress' && o.assignedName" :label="o.assignedTo === auth.user?.id ? 'com você' : `com ${o.assignedName}`" color="neutral" variant="outline" size="sm" icon="i-lucide-hand" />
                    <UBadge v-if="o.status === 'converted' && o.saleStatus" :label="saleStatusLabels[o.saleStatus]" color="neutral" variant="outline" size="sm" />
                    <UBadge v-if="o.attachmentCount" :label="String(o.attachmentCount)" icon="i-lucide-paperclip" color="neutral" variant="outline" size="sm" />
                    <UBadge v-if="!o.customer && o.status !== 'discarded'" label="cliente não identificado" color="warning" variant="outline" size="sm" />
                  </div>
                </div>
              </button>
            </li>
          </ul>
          <div v-else-if="!loading" class="mt-6 text-center text-sm text-muted" data-testid="inbox-empty">
            {{ tab === 'open' ? 'Nenhum pedido esperando. Tudo atendido.' : tab === 'mine' ? 'Nenhum pedido com você.' : 'Nenhum pedido.' }}
          </div>
          <div v-if="(data?.total ?? 0) > PAGE" class="mt-3 flex justify-center">
            <UPagination v-model:page="page" :total="data?.total ?? 0" :items-per-page="PAGE" />
          </div>
        </UPageCard>
      </div>

      <InboxPanel v-model:open="panelOpen" :order-id="selected" />
      <InboxNewModal v-model:open="newOpen" @created="created" />
    </template>
  </UDashboardPanel>
</template>
