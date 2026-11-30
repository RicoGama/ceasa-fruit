<script setup lang="ts">
import type { StockLocation } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock_locations.edit' })
useHead({ title: 'Locais de estoque · CEASA Fruit' })

// Onde a mercadoria fica: o box, as câmaras frias, um depósito
// (api/internal/stocklocation). Cada câmara tem a faixa de temperatura em que
// deve trabalhar; o monitoramento vai avisar quando sair dela.

const api = useApi()
const toast = useToast()
const confirm = useConfirm()

const showInactive = ref(false)
const { data, refresh } = await useAsyncData('stock-locations-page', async () => {
  const { data } = await api.GET('/stock-locations', { params: { query: { includeInactive: showInactive.value } } })
  return (data?.items ?? []) as StockLocation[]
}, { watch: [showInactive] })
useLiveRefresh('stock_locations', refresh)
const locations = computed(() => data.value ?? [])

const kindIcon: Record<StockLocation['kind'], string> = {
  box: 'i-lucide-store',
  cold_room: 'i-lucide-snowflake',
  warehouse: 'i-lucide-warehouse',
  other: 'i-lucide-map-pin',
}
const kindOptions = toOptions(stockLocationKindLabels)

const temp = (t?: string | null) => (t == null ? '' : `${t.replace('.', ',')}\u00a0°C`) // espaço que não quebra: "-1,5 °C" fica junto
function rangeText(l: StockLocation) {
  if (l.kind !== 'cold_room') return ''
  if (l.minTemp && l.maxTemp) return `de ${temp(l.minTemp)} a ${temp(l.maxTemp)}`
  if (l.minTemp) return `a partir de ${temp(l.minTemp)}`
  if (l.maxTemp) return `até ${temp(l.maxTemp)}`
  return 'faixa de temperatura não informada'
}

// --- Formulário ------------------------------------------------------------------------
const open = ref(false)
const editing = ref<StockLocation | null>(null)
const form = reactive({
  name: '',
  kind: 'cold_room' as StockLocation['kind'],
  minTemp: null as number | null,
  maxTemp: null as number | null,
  isDefault: false,
  notes: '',
  active: true,
})
const saving = ref(false)
const formError = ref('')

function startNew() {
  editing.value = null
  Object.assign(form, { name: '', kind: 'cold_room', minTemp: null, maxTemp: null, isDefault: false, notes: '', active: true })
  formError.value = ''
  open.value = true
}

function startEdit(l: StockLocation) {
  editing.value = l
  Object.assign(form, {
    name: l.name, kind: l.kind,
    minTemp: l.minTemp != null ? Number(l.minTemp) : null,
    maxTemp: l.maxTemp != null ? Number(l.maxTemp) : null,
    isDefault: l.isDefault, notes: l.notes ?? '', active: l.active,
  })
  formError.value = ''
  open.value = true
}

// O padrão só deixa de ser quando outro é marcado (a API confere também).
const defaultLocked = computed(() => !!editing.value?.isDefault)

const toTemp = (n: number | null) => (n == null ? undefined : (Math.round(n * 10) / 10).toFixed(1).replace(/\.0$/, ''))

async function save() {
  formError.value = ''
  if (form.name.trim().length < 2) {
    formError.value = 'Informe o nome do local'
    return
  }
  const cold = form.kind === 'cold_room'
  if (cold && form.minTemp != null && form.maxTemp != null && form.minTemp >= form.maxTemp) {
    formError.value = 'A temperatura máxima precisa ser maior que a mínima'
    return
  }
  saving.value = true
  const body = {
    name: form.name.trim(),
    kind: form.kind,
    minTemp: cold ? toTemp(form.minTemp) : undefined,
    maxTemp: cold ? toTemp(form.maxTemp) : undefined,
    isDefault: form.isDefault,
    notes: form.notes.trim() || undefined,
  }
  const l = editing.value
  const { error } = l
    ? await api.PUT('/stock-locations/{id}', { params: { path: { id: l.id } }, body: { ...body, active: form.active, version: l.version } })
    : await api.POST('/stock-locations', { body })
  saving.value = false
  if (error) {
    formError.value = apiErrorMessage(error)
    return
  }
  toast.add({ title: l ? 'Local atualizado' : 'Local cadastrado', color: 'success' })
  open.value = false
  await refresh()
}

async function deactivate(l: StockLocation) {
  const ok = await confirm({
    title: `Inativar “${l.name}”?`,
    description: 'Ele deixa de aparecer para escolher nas entradas e saídas de mercadoria.',
    confirmLabel: 'Inativar',
    color: 'warning',
  })
  if (!ok) return
  const { error } = await api.DELETE('/stock-locations/{id}', { params: { path: { id: l.id } } })
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'error' })
    return
  }
  toast.add({ title: 'Local inativado', color: 'success' })
  await refresh()
}
</script>

<template>
  <UDashboardPanel id="stock-locations">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton label="Novo local" icon="i-lucide-plus" @click="startNew" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UPageCard
          title="Locais de estoque"
          description="Onde a mercadoria fica. O local padrão é para onde ela vai quando ninguém escolhe; em cada câmara fria, informe a faixa de temperatura em que ela deve trabalhar."
        >
          <UCheckbox v-model="showInactive" label="Mostrar os inativos" />
          <ul class="mt-2 divide-y divide-default">
            <li v-for="l in locations" :key="l.id" class="flex flex-wrap items-center gap-3 py-3" data-testid="stock-location">
              <span class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-elevated">
                <UIcon :name="kindIcon[l.kind]" class="size-5" :class="l.kind === 'cold_room' ? 'text-info' : 'text-muted'" />
              </span>
              <div class="min-w-0 flex-1">
                <p class="flex flex-wrap items-center gap-2 font-medium text-highlighted">
                  {{ l.name }}
                  <UBadge v-if="l.isDefault" label="Padrão" color="primary" variant="subtle" size="sm" />
                  <UBadge v-if="!l.active" label="Inativo" color="neutral" variant="subtle" size="sm" />
                </p>
                <p class="text-sm text-muted">
                  {{ stockLocationKindLabels[l.kind] }}<template v-if="rangeText(l)">
                    · {{ rangeText(l) }}
                  </template>
                </p>
              </div>
              <div class="flex gap-1">
                <AuditHistoryButton entity-type="stock_location" :entity-id="l.id" :title="l.name" />
                <UButton label="Editar" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" @click="startEdit(l)" />
                <UButton
                  v-if="l.active && !l.isDefault"
                  label="Inativar"
                  size="sm"
                  color="warning"
                  variant="ghost"
                  icon="i-lucide-archive"
                  @click="deactivate(l)"
                />
              </div>
            </li>
          </ul>
        </UPageCard>
      </div>

      <UModal v-model:open="open" :title="editing ? `Editar “${editing.name}”` : 'Novo local de estoque'">
        <template #body>
          <form id="stock-location-form" class="space-y-4" @submit.prevent="save">
            <div class="grid gap-4 sm:grid-cols-2">
              <UFormField label="Nome" required>
                <UInput v-model="form.name" placeholder="Ex.: Câmara 1" class="w-full" />
              </UFormField>
              <UFormField label="Tipo">
                <USelect v-model="form.kind" :items="kindOptions" class="w-full" />
              </UFormField>
              <template v-if="form.kind === 'cold_room'">
                <UFormField label="Temperatura mínima (°C)">
                  <UInputNumber
                    :step-snapping="false"
                    v-model="form.minTemp"
                    :step="0.5"
                    :min="-50"
                    :max="60"
                    :format-options="{ maximumFractionDigits: 1 }"
                    placeholder="Ex.: 0"
                    class="w-full"
                  />
                </UFormField>
                <UFormField label="Temperatura máxima (°C)">
                  <UInputNumber
                    :step-snapping="false"
                    v-model="form.maxTemp"
                    :step="0.5"
                    :min="-50"
                    :max="60"
                    :format-options="{ maximumFractionDigits: 1 }"
                    placeholder="Ex.: 4"
                    class="w-full"
                  />
                </UFormField>
              </template>
            </div>
            <UFormField label="Observações">
              <UTextarea v-model="form.notes" :rows="2" placeholder="Ex.: só frutas; banana nunca" class="w-full" />
            </UFormField>
            <UCheckbox
              v-model="form.isDefault"
              :disabled="defaultLocked"
              label="Local padrão (para onde a mercadoria vai quando ninguém escolhe)"
              :description="defaultLocked ? 'Para mudar, marque outro local como padrão.' : undefined"
            />
            <UCheckbox v-if="editing && !editing.isDefault" v-model="form.active" label="Ativo" />
            <UAlert v-if="formError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="formError" />
          </form>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
            <UButton type="submit" form="stock-location-form" label="Salvar" icon="i-lucide-check" :loading="saving" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
