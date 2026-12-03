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
  return data ?? { items: [] as SiteItem[], products: [] as OffSiteProduct[], sync: null as SiteSync | null }
})
useLiveRefresh('site', refresh)
useLiveRefresh('products', refresh) // nome do produto mudou, produto novo...
const items = computed(() => data.value?.items ?? [])
const offSite = computed(() => data.value?.products ?? [])
const sync = computed(() => data.value?.sync ?? null)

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

// --- Formulário ------------------------------------------------------------------------
const open = ref(false)
const editing = ref<SiteItem | null>(null)
const form = reactive({
  productId: undefined as number | undefined,
  name: '',
  category: 'fruit' as SiteItem['category'],
  description: '',
  selectOption: false,
  line: 'none' as 'none' | 'faisaozinho' | 'select',
  active: true,
})
const lineOptions = [{ label: 'Não (produto avulso)', value: 'none' }, ...toOptions(siteLineLabels)]
const categoryOptions = toOptions(siteCategoryLabels)
const productOptions = computed(() => offSite.value.map(p => ({ label: p.name, value: p.id })))
const saving = ref(false)
const formError = ref('')

// Produto escolhido: a categoria do site acompanha a do cadastro (ovos → Ovos).
watch(() => form.productId, (id) => {
  if (editing.value || !id) return
  const p = offSite.value.find(x => x.id === id)
  if (p) form.category = p.category === 'egg' ? 'egg' : categoryFilter.value === 'exotic' ? 'exotic' : 'fruit'
})
const productName = computed(() => editing.value?.productName ?? offSite.value.find(p => p.id === form.productId)?.name ?? '')

function startNew() {
  editing.value = null
  Object.assign(form, {
    productId: undefined,
    name: '',
    category: categoryFilter.value === 'all' ? 'fruit' : categoryFilter.value,
    description: '', selectOption: false, line: 'none', active: true,
  })
  formError.value = ''
  open.value = true
}

function startEdit(i: SiteItem) {
  editing.value = i
  Object.assign(form, {
    productId: i.productId, name: i.name ?? '', category: i.category, description: i.description ?? '',
    selectOption: i.selectOption, line: i.line ?? 'none', active: i.active,
  })
  formError.value = ''
  open.value = true
}

async function save() {
  formError.value = ''
  if (!editing.value && !form.productId) {
    formError.value = 'Escolha o produto'
    return
  }
  saving.value = true
  const body = {
    name: form.name.trim() || undefined,
    category: form.category,
    description: form.description.trim() || undefined,
    selectOption: form.selectOption,
    line: form.line === 'none' ? undefined : form.line,
    active: form.active,
  }
  const it = editing.value
  const { error } = it
    ? await api.PUT('/site/items/{id}', { params: { path: { id: it.id } }, body: { ...body, version: it.version } })
    : await api.POST('/site/items', { body: { ...body, productId: form.productId! } })
  saving.value = false
  if (error) {
    formError.value = apiErrorMessage(error)
    return
  }
  toast.add({ title: it ? 'Item atualizado' : 'Produto incluído no site', description: 'Vai para o site em até um minuto.', color: 'success' })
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
          <UButton label="Pôr produto no site" icon="i-lucide-plus" :disabled="!offSite.length" @click="startNew" />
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
          <UTabs v-model="categoryFilter" :items="categoryTabs" :content="false" size="sm" class="w-full" />
          <ul class="divide-y divide-default">
            <li v-for="(i, idx) in shown" :key="i.id" class="flex flex-wrap items-center gap-3 py-3" data-testid="site-item">
              <div class="flex flex-col">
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
              Nenhum produto no site ainda. Use <strong>Pôr produto no site</strong> para escolher os produtos do cadastro que aparecem lá.
            </template>
            <template v-else>
              O site mostra produtos do cadastro.
              <ULink to="/app/products" class="text-primary">Cadastre os produtos</ULink> e depois escolha aqui quais aparecem no site.
            </template>
          </div>
        </UPageCard>
      </div>

      <UModal v-model:open="open" :title="editing ? `Editar “${editing.displayName}” no site` : 'Pôr produto no site'">
        <template #body>
          <form id="site-item-form" class="space-y-4" @submit.prevent="save">
            <UFormField v-if="!editing" label="Produto" required>
              <USelectMenu
                v-model="form.productId"
                :items="productOptions"
                value-key="value"
                placeholder="Escolha um produto do cadastro"
                :search-input="{ placeholder: 'Buscar produto' }"
                class="w-full"
                data-testid="site-product"
              />
            </UFormField>
            <div class="grid gap-4 sm:grid-cols-2">
              <UFormField label="Nome no site" hint="Opcional" :description="editing ? `Produto: ${editing.productName}` : undefined">
                <UInput v-model="form.name" :placeholder="productName || 'O nome do produto'" class="w-full" />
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
