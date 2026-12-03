<script setup lang="ts">
import type { OffSiteProduct, SiteItem, SiteSync } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'site.edit' })
useHead({ title: 'Catálogo do site · CEASA Fruit' })

// O que aparece na página de produtos do site (que fica numa VPS, fora do
// box). Cada item é um produto do cadastro: aqui se escolhe quais aparecem e
// o que só o site precisa (categoria, descrição, opção Select). O nome vem do
// produto, a menos que se dê um nome próprio para o site. O sistema envia o catálogo para o site sozinho quando algo muda
// (api/internal/site); aqui também dá para mandar na hora.

const api = useApi()
const toast = useToast()

const { data, refresh } = await useAsyncData('site-items', async () => {
  const { data } = await api.GET('/site/items')
  return data ?? { items: [] as SiteItem[], products: [] as OffSiteProduct[], sync: null as SiteSync | null, sortMode: 'manual' as const }
})
useLiveRefresh('daily_prices', refresh) // ordem por preço
useLiveRefresh('site', refresh)
useLiveRefresh('products', refresh) // nome do produto mudou, produto novo...
const items = computed(() => data.value?.items ?? [])
const offSite = computed(() => data.value?.products ?? [])
const sync = computed(() => data.value?.sync ?? null)

// --- Ordem no site -----------------------------------------------------------------------
// Manual: as setas. Nome e preço: o site segue sozinho (o preço do dia da
// unidade de estoque; sem preço publicado hoje, vai para o fim).
type SortMode = keyof typeof siteSortLabels
const sortMode = computed(() => (data.value?.sortMode ?? 'manual') as SortMode)
const sortOptions = toOptions(siteSortLabels)
const byPrice = computed(() => sortMode.value === 'price_asc' || sortMode.value === 'price_desc')
const savingSort = ref(false)
async function setSort(mode: SortMode) {
  if (mode === sortMode.value) return
  savingSort.value = true
  const { error } = await api.PUT('/site/sort', { body: { sortMode: mode } })
  savingSort.value = false
  if (error) toast.add({ title: apiErrorMessage(error), color: 'error' })
  await refresh()
}

const categoryFilter = ref<'all' | SiteItem['category']>('all')
const categoryTabs = [
  { label: 'Todos', value: 'all' },
  ...toOptions(siteCategoryLabels),
]
const shown = computed(() => items.value.filter(i => categoryFilter.value === 'all' || i.category === categoryFilter.value))
const activeCount = computed(() => items.value.filter(i => i.active && i.productActive).length)

// --- Situação do envio -----------------------------------------------------------------
const dateTime = (s?: string | null) => (s ? new Date(s).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' }) : '')
const syncState = computed(() => {
  const s = sync.value
  if (!s) return null
  if (!s.configured) {
    return { color: 'neutral' as const, icon: 'i-lucide-unplug', title: 'O envio para o site não está configurado', text: 'Falta informar o endereço do site e o segredo combinado no servidor (SITE_URL e SITE_TOKEN). As alterações ficam guardadas e vão quando estiver configurado.' }
  }
  const failing = s.lastErrorAt && (!s.lastSuccessAt || s.lastErrorAt > s.lastSuccessAt)
  if (failing) {
    return { color: 'error' as const, icon: 'i-lucide-cloud-alert', title: 'O site não recebeu a última versão', text: `Última tentativa em ${dateTime(s.lastErrorAt)}. O sistema tenta de novo a cada minuto.${s.lastSuccessAt ? ` Último envio certo: ${dateTime(s.lastSuccessAt)}.` : ''}` }
  }
  if (s.pending || !s.lastSuccessAt) {
    return { color: 'warning' as const, icon: 'i-lucide-cloud-upload', title: 'Enviando as alterações para o site', text: 'Leva até um minuto para aparecer lá.' }
  }
  return { color: 'success' as const, icon: 'i-lucide-cloud-check', title: 'O site está em dia', text: `Último envio em ${dateTime(s.lastSuccessAt)}.` }
})

const pushing = ref(false)
async function pushNow() {
  pushing.value = true
  const { error } = await api.POST('/site/push')
  pushing.value = false
  await refresh()
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  toast.add({ title: 'Catálogo enviado para o site', color: 'success' })
}

// --- Ordem -----------------------------------------------------------------------------
// A ordem vale para o site inteiro; as setas trocam o item com o vizinho
// da mesma lista que está na tela.
const moving = ref(false)
async function move(item: SiteItem, dir: -1 | 1) {
  const list = shown.value
  const i = list.findIndex(x => x.id === item.id)
  const other = list[i + dir]
  if (!other) return
  const ids = items.value.map(x => x.id)
  const a = ids.indexOf(item.id)
  const b = ids.indexOf(other.id)
  ids[a] = other.id
  ids[b] = item.id
  moving.value = true
  const { error } = await api.PUT('/site/items-order', { body: { ids } })
  moving.value = false
  if (error) toast.add({ title: apiErrorMessage(error), color: 'error' })
  await refresh()
}

// --- Pôr produtos no site (vários de uma vez) -------------------------------------------
// Lista os produtos ativos fora do site com caixas de marcar. Os detalhes de
// cada um (descrição, opção Select, nome próprio) se ajustam depois em Editar.
const bulkOpen = ref(false)
const bulkSearch = ref('')
const bulkProductCategory = ref<'all' | OffSiteProduct['category']>('all')
const bulkSiteCategory = ref<'auto' | SiteItem['category']>('auto')
const bulkSelected = ref(new Set<number>())
const bulkSaving = ref(false)
const bulkProductCategoryOptions = computed(() => [
  { label: 'Todas as categorias', value: 'all' },
  ...toOptions(productCategoryLabels).filter(o => offSite.value.some(p => p.category === o.value)),
])
const bulkSiteCategoryOptions = [
  { label: 'Automática (ovos em Ovos, o resto em Frutas)', value: 'auto' },
  ...toOptions(siteCategoryLabels),
]
const norm = (t: string) => t.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
const bulkShown = computed(() => offSite.value
  .filter(p => bulkProductCategory.value === 'all' || p.category === bulkProductCategory.value)
  .filter(p => !bulkSearch.value.trim() || norm(p.name).includes(norm(bulkSearch.value.trim())))
  .sort((a, b) => a.name.localeCompare(b.name, 'pt-BR')))
const bulkAllShownSelected = computed(() => bulkShown.value.length > 0 && bulkShown.value.every(p => bulkSelected.value.has(p.id)))

function startBulk() {
  bulkSearch.value = ''
  bulkProductCategory.value = 'all'
  bulkSiteCategory.value = 'auto'
  bulkSelected.value = new Set()
  bulkOpen.value = true
}
function toggleBulk(id: number, on: boolean) {
  const next = new Set(bulkSelected.value)
  if (on) next.add(id)
  else next.delete(id)
  bulkSelected.value = next
}
function toggleAllShown(on: boolean) {
  const next = new Set(bulkSelected.value)
  for (const p of bulkShown.value) {
    if (on) next.add(p.id)
    else next.delete(p.id)
  }
  bulkSelected.value = next
}
async function saveBulk() {
  if (!bulkSelected.value.size) return
  bulkSaving.value = true
  const { data: res, error } = await api.POST('/site/items-bulk', {
    body: {
      productIds: [...bulkSelected.value],
      category: bulkSiteCategory.value === 'auto' ? undefined : bulkSiteCategory.value,
    },
  })
  bulkSaving.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  const n = res?.added ?? 0
  toast.add({
    title: n === 1 ? '1 produto incluído no site' : `${n} produtos incluídos no site`,
    description: 'Vão para o site em até um minuto. Ajuste descrição e opção Select em Editar.',
    color: 'success',
  })
  bulkOpen.value = false
  await refresh()
}

// --- Formulário (editar um item) -----------------------------------------------------------
const open = ref(false)
const editing = ref<SiteItem | null>(null)
const form = reactive({
  name: '',
  category: 'fruit' as SiteItem['category'],
  description: '',
  selectOption: false,
  line: 'none' as 'none' | 'faisaozinho' | 'select',
  active: true,
})
const lineOptions = [{ label: 'Não (produto avulso)', value: 'none' }, ...toOptions(siteLineLabels)]
const categoryOptions = toOptions(siteCategoryLabels)
const saving = ref(false)
const formError = ref('')


function startEdit(i: SiteItem) {
  editing.value = i
  Object.assign(form, {
    name: i.name ?? '', category: i.category, description: i.description ?? '',
    selectOption: i.selectOption, line: i.line ?? 'none', active: i.active,
  })
  formError.value = ''
  open.value = true
}

async function save() {
  formError.value = ''
  const it = editing.value
  if (!it) return
  saving.value = true
  const body = {
    name: form.name.trim() || undefined,
    category: form.category,
    description: form.description.trim() || undefined,
    selectOption: form.selectOption,
    line: form.line === 'none' ? undefined : form.line,
    active: form.active,
  }
  const { error } = await api.PUT('/site/items/{id}', { params: { path: { id: it.id } }, body: { ...body, version: it.version } })
  saving.value = false
  if (error) {
    formError.value = apiErrorMessage(error)
    return
  }
  toast.add({ title: 'Item atualizado', description: 'Vai para o site em até um minuto.', color: 'success' })
  open.value = false
  await refresh()
}

async function toggleActive(i: SiteItem) {
  const { error } = await api.PUT('/site/items/{id}', {
    params: { path: { id: i.id } },
    body: {
      name: i.name ?? undefined, category: i.category, description: i.description ?? undefined,
      selectOption: i.selectOption, line: i.line ?? undefined, active: !i.active, version: i.version,
    },
  })
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
  }
  await refresh()
}
</script>

<template>
  <UDashboardPanel id="site-catalog">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton label="Pôr produtos no site" icon="i-lucide-plus" :disabled="!offSite.length" data-testid="site-bulk-open" @click="startBulk" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UAlert
          v-if="syncState"
          :color="syncState.color"
          variant="subtle"
          :icon="syncState.icon"
          :title="syncState.title"
          :description="syncState.text"
          data-testid="site-sync"
          :actions="sync?.configured ? [{ label: 'Enviar agora', icon: 'i-lucide-send', color: 'neutral', variant: 'outline', loading: pushing, onClick: pushNow }] : undefined"
        />
        <p v-if="sync?.lastError && syncState?.color === 'error'" class="-mt-4 px-1 text-xs text-muted">
          Detalhe técnico: {{ sync.lastError }}
        </p>

        <UPageCard
          title="Catálogo do site"
          :description="`O que aparece na página de produtos do site (${activeCount} ${activeCount === 1 ? 'item visível' : 'itens visíveis'}). O site não mostra preço nem estoque: o visitante monta a cotação e o comercial responde.`"
        >
          <div class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
            <UTabs v-model="categoryFilter" :items="categoryTabs" :content="false" size="sm" class="w-full sm:max-w-md" />
            <UFormField label="Ordem no site" class="sm:w-64">
              <USelect
                :model-value="sortMode"
                :items="sortOptions"
                :loading="savingSort"
                class="w-full"
                data-testid="site-sort"
                @update:model-value="v => setSort(v as SortMode)"
              />
            </UFormField>
          </div>
          <p v-if="sortMode !== 'manual'" class="text-xs text-muted">
            O site segue essa ordem sozinho<template v-if="byPrice">
              e se reorganiza quando o preço do dia muda. Vale o preço da unidade de estoque; produto sem preço publicado hoje vai para o fim</template>.
            Para escolher a ordem à mão, volte para “Manual”.
          </p>
          <ul class="divide-y divide-default">
            <li v-for="(i, idx) in shown" :key="i.id" class="flex flex-wrap items-center gap-3 py-3" data-testid="site-item">
              <div v-if="sortMode === 'manual'" class="flex flex-col">
                <UButton
                  icon="i-lucide-chevron-up"
                  size="xs"
                  color="neutral"
                  variant="ghost"
                  :disabled="idx === 0 || moving"
                  aria-label="Subir"
                  @click="move(i, -1)"
                />
                <UButton
                  icon="i-lucide-chevron-down"
                  size="xs"
                  color="neutral"
                  variant="ghost"
                  :disabled="idx === shown.length - 1 || moving"
                  aria-label="Descer"
                  @click="move(i, 1)"
                />
              </div>
              <div class="min-w-0 flex-1">
                <p class="flex flex-wrap items-center gap-2 font-medium" :class="i.active && i.productActive ? 'text-highlighted' : 'text-muted line-through'">
                  {{ i.displayName }}
                  <UBadge v-if="i.selectOption" label="Opção Select" color="primary" variant="subtle" size="sm" />
                  <UBadge v-if="i.line" :label="`Linha ${siteLineLabels[i.line]}`" color="warning" variant="subtle" size="sm" />
                  <UBadge v-if="!i.active" label="Fora do site" color="neutral" variant="subtle" size="sm" class="no-underline" />
                  <UBadge v-else-if="!i.productActive" label="Produto inativo" color="neutral" variant="subtle" size="sm" class="no-underline" />
                  <template v-if="byPrice">
                    <span v-if="i.todayPrice" class="text-sm font-normal text-muted tabular-nums">{{ formatMoney(i.todayPrice) }} hoje</span>
                    <UBadge v-else label="Sem preço hoje" color="neutral" variant="outline" size="sm" />
                  </template>
                </p>
                <p v-if="i.name" class="text-xs text-dimmed">
                  Produto: {{ i.productName }}
                </p>
                <p class="text-sm text-muted">
                  {{ siteCategoryLabels[i.category] }}<template v-if="i.description">
                    · {{ i.description }}
                  </template>
                </p>
              </div>
              <div class="flex basis-full justify-end gap-1 sm:basis-auto">
                <AuditHistoryButton entity-type="site_item" :entity-id="i.id" :title="i.displayName" />
                <UButton label="Editar" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" @click="startEdit(i)" />
                <UButton
                  :label="i.active ? 'Tirar do site' : 'Voltar ao site'"
                  size="sm"
                  :color="i.active ? 'warning' : 'success'"
                  variant="ghost"
                  :icon="i.active ? 'i-lucide-eye-off' : 'i-lucide-eye'"
                  data-testid="site-item-toggle"
                  @click="toggleActive(i)"
                />
              </div>
            </li>
          </ul>
          <div v-if="!shown.length" class="py-8 text-center text-sm text-muted" data-testid="site-empty">
            <template v-if="items.length">
              Nenhum produto nesta categoria do site.
            </template>
            <template v-else-if="offSite.length">
              Nenhum produto no site ainda. Use <strong>Pôr produtos no site</strong> para escolher, de uma vez, os produtos do cadastro que aparecem lá.
            </template>
            <template v-else>
              O site mostra produtos do cadastro.
              <ULink to="/app/products" class="text-primary">Cadastre os produtos</ULink> e depois escolha aqui quais aparecem no site.
            </template>
          </div>
        </UPageCard>
      </div>

      <UModal v-model:open="bulkOpen" title="Pôr produtos no site" :description="`${offSite.length} ${offSite.length === 1 ? 'produto ativo ainda não está' : 'produtos ativos ainda não estão'} no site`" :ui="{ content: 'sm:max-w-2xl' }">
        <template #body>
          <div class="space-y-4">
            <div class="grid gap-3 sm:grid-cols-[1fr_auto]">
              <UInput v-model="bulkSearch" icon="i-lucide-search" placeholder="Buscar produto" class="w-full" data-testid="site-bulk-search" />
              <USelect v-model="bulkProductCategory" :items="bulkProductCategoryOptions" class="w-full sm:w-52" aria-label="Categoria do produto" />
            </div>
            <div class="rounded-lg border border-default">
              <div class="flex items-center justify-between gap-3 border-b border-default px-3 py-2">
                <UCheckbox
                  :model-value="bulkAllShownSelected"
                  :disabled="!bulkShown.length"
                  :label="`Marcar todos os ${bulkShown.length} da lista`"
                  data-testid="site-bulk-all"
                  @update:model-value="v => toggleAllShown(!!v)"
                />
                <span class="text-sm text-muted">{{ bulkSelected.size }} {{ bulkSelected.size === 1 ? 'marcado' : 'marcados' }}</span>
              </div>
              <ul class="max-h-80 divide-y divide-default overflow-y-auto">
                <li v-for="p in bulkShown" :key="p.id" class="px-3 py-2">
                  <UCheckbox
                    :model-value="bulkSelected.has(p.id)"
                    :label="p.name"
                    :description="productCategoryLabels[p.category as keyof typeof productCategoryLabels]"
                    data-testid="site-bulk-product"
                    @update:model-value="v => toggleBulk(p.id, !!v)"
                  />
                </li>
                <li v-if="!bulkShown.length" class="px-3 py-6 text-center text-sm text-muted">
                  Nenhum produto com esse filtro.
                </li>
              </ul>
            </div>
            <UFormField label="Categoria no site">
              <USelect v-model="bulkSiteCategory" :items="bulkSiteCategoryOptions" class="w-full" />
            </UFormField>
          </div>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="bulkOpen = false" />
            <UButton
              :label="bulkSelected.size ? `Pôr ${bulkSelected.size} no site` : 'Pôr no site'"
              icon="i-lucide-check"
              :disabled="!bulkSelected.size"
              :loading="bulkSaving"
              data-testid="site-bulk-save"
              @click="saveBulk"
            />
          </div>
        </template>
      </UModal>

      <UModal v-model:open="open" :title="editing ? `Editar “${editing.displayName}” no site` : ''">
        <template #body>
          <form id="site-item-form" class="space-y-4" @submit.prevent="save">
            <div class="grid gap-4 sm:grid-cols-2">
              <UFormField label="Nome no site" hint="Opcional" :description="editing ? `Produto: ${editing.productName}` : undefined">
                <UInput v-model="form.name" :placeholder="editing?.productName" class="w-full" />
              </UFormField>
              <UFormField label="Categoria no site">
                <USelect v-model="form.category" :items="categoryOptions" class="w-full" />
              </UFormField>
            </div>
            <UFormField label="Descrição curta" hint="Até 200 letras">
              <UTextarea v-model="form.description" :rows="2" :maxlength="200" placeholder="Ex.: Variedade, calibre e embalagem na cotação." class="w-full" />
            </UFormField>
            <UFormField label="É uma linha própria?" description="Mostra o link “Conhecer a linha” no site.">
              <USelect v-model="form.line" :items="lineOptions" class="w-full" />
            </UFormField>
            <UCheckbox v-model="form.selectOption" label="Pode ser cotado na linha Faisão Select" description="Mostra o botão “Cotar Faisão Select”." />
            <UCheckbox v-model="form.active" label="Aparece no site" />
            <p class="text-xs text-muted">
              Vazio, o nome no site é o do cadastro e acompanha as mudanças do produto. Use um nome próprio para algo mais simples (ex.: “Maçã” em vez de “Maçã Gala Extra”).
            </p>
            <UAlert v-if="formError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="formError" />
          </form>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
            <UButton type="submit" form="site-item-form" label="Salvar" icon="i-lucide-check" :loading="saving" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
