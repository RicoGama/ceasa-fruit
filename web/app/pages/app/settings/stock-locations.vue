<script setup lang="ts">
import type { StockLocation, Unit } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'stock_locations.edit' })
useHead({ title: 'Boxes e locais de estoque · CEASA Fruit' })

// Os boxes da empresa na CEASA (api/internal/unit) e, em cada um, onde a
// mercadoria fica: o próprio box, as câmaras frias, um depósito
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

// --- Boxes -------------------------------------------------------------------------------
const boxes = useUnits()
const { data: allUnits, refresh: refreshUnits } = await useAsyncData('units-page', async () => {
  const { data } = await api.GET('/units', { params: { query: { includeInactive: true } } })
  return (data?.items ?? []) as Unit[]
})
useLiveRefresh(['units', 'stock_locations', 'stock'], refreshUnits)
const unitList = computed(() => (allUnits.value ?? []).filter(u => u.active || showInactive.value))
// Os locais agrupados por box (na ordem dos boxes).
const groups = computed(() => unitList.value.map(u => ({ unit: u, locations: locations.value.filter(l => l.unitId === u.id) })))
const multi = computed(() => (allUnits.value ?? []).filter(u => u.active).length > 1)

const unitOpen = ref(false)
const editingUnit = ref<Unit | null>(null)
const unitForm = reactive({ name: '', notes: '', isMain: false, active: true })
const unitError = ref('')
const unitSaving = ref(false)
function newUnit() {
  editingUnit.value = null
  Object.assign(unitForm, { name: '', notes: '', isMain: false, active: true })
  unitError.value = ''
  unitOpen.value = true
}
function editUnit(u: Unit) {
  editingUnit.value = u
  Object.assign(unitForm, { name: u.name, notes: u.notes ?? '', isMain: u.isMain, active: u.active })
  unitError.value = ''
  unitOpen.value = true
}
async function saveUnit() {
  unitError.value = ''
  if (unitForm.name.trim().length < 2) return void (unitError.value = 'Informe o nome do box')
  unitSaving.value = true
  const u = editingUnit.value
  const body = { name: unitForm.name.trim(), notes: unitForm.notes.trim() || undefined }
  const { error } = u
    ? await api.PUT('/units/{id}', { params: { path: { id: u.id } }, body: { ...body, isMain: unitForm.isMain, active: unitForm.active, version: u.version } })
    : await api.POST('/units', { body })
  unitSaving.value = false
  if (error) return void (unitError.value = apiErrorMessage(error))
  toast.add({ title: u ? 'Box atualizado' : 'Box cadastrado', description: u ? undefined : 'Ele já vem com o local "Box" (o padrão dele).', color: 'success' })
  unitOpen.value = false
  await Promise.all([refreshUnits(), refresh(), boxes.load()])
}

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
  unitId: undefined as number | undefined,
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

function startNew(unitId?: number) {
  editing.value = null
  Object.assign(form, { unitId: unitId ?? boxes.current.value ?? undefined, name: '', kind: 'cold_room', minTemp: null, maxTemp: null, isDefault: false, notes: '', active: true })
  formError.value = ''
  open.value = true
}

function startEdit(l: StockLocation) {
  editing.value = l
  Object.assign(form, {
    unitId: l.unitId, name: l.name, kind: l.kind,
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
    unitId: form.unitId ?? undefined,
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
          <UButton label="Novo box" icon="i-lucide-store" color="neutral" variant="outline" data-testid="unit-new" @click="newUnit" />
          <UButton label="Novo local" icon="i-lucide-plus" @click="startNew()" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UPageCard
          title="Boxes e locais de estoque"
          description="Cada box tem o seu estoque, os seus balcões e as suas vendas. Dentro do box, o local padrão é para onde a mercadoria vai quando ninguém escolhe; em cada câmara fria, informe a faixa de temperatura em que ela deve trabalhar."
        >
          <UCheckbox v-model="showInactive" label="Mostrar os inativos" />
        </UPageCard>
        <UPageCard v-for="g in groups" :key="g.unit.id" variant="subtle" data-testid="unit-group">
          <div class="flex flex-wrap items-center gap-3">
            <span class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-accent-soft text-brand-800 dark:text-brand-200">
              <UIcon name="i-lucide-store" class="size-5" />
            </span>
            <div class="min-w-0 flex-1">
              <p class="flex flex-wrap items-center gap-2 text-lg font-semibold text-highlighted">
                {{ g.unit.name }}
                <UBadge v-if="g.unit.isMain" label="Principal" color="primary" variant="subtle" size="sm" />
                <UBadge v-if="!g.unit.active" label="Inativo" color="neutral" variant="subtle" size="sm" />
              </p>
              <p class="text-sm text-muted">
                {{ g.unit.lots }} {{ g.unit.lots === 1 ? 'lote' : 'lotes' }} com saldo<template v-if="g.unit.isMain && multi">
                  · onde fica o servidor
                </template>
              </p>
            </div>
            <div class="flex gap-1">
              <AuditHistoryButton entity-type="unit" :entity-id="g.unit.id" :title="g.unit.name" />
              <UButton label="Editar box" size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" data-testid="unit-edit" @click="editUnit(g.unit)" />
              <UButton v-if="g.unit.active" label="Local" size="sm" color="neutral" variant="outline" icon="i-lucide-plus" @click="startNew(g.unit.id)" />
            </div>
          </div>
          <ul class="mt-2 divide-y divide-default">
            <li v-for="l in g.locations" :key="l.id" class="flex flex-wrap items-center gap-3 py-3" data-testid="stock-location">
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
              <UFormField v-if="multi" label="Box" class="sm:col-span-2">
                <USelect v-model="form.unitId" :items="boxes.items()" :disabled="!!editing?.isDefault" class="w-full" data-testid="location-unit" />
              </UFormField>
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

      <UModal v-model:open="unitOpen" :title="editingUnit ? `Editar “${editingUnit.name}”` : 'Novo box'" :description="editingUnit ? undefined : 'Um box na CEASA com estoque, balcões e vendas próprios. Ele já nasce com o local “Box”.'">
        <template #body>
          <form id="unit-form" class="space-y-4" @submit.prevent="saveUnit">
            <UFormField label="Nome" required>
              <UInput v-model="unitForm.name" placeholder="Ex.: Box do pavilhão 21" class="w-full" autofocus data-testid="unit-name" />
            </UFormField>
            <UFormField label="Observações">
              <UTextarea v-model="unitForm.notes" :rows="2" placeholder="Ex.: pavilhão, número do box" class="w-full" />
            </UFormField>
            <template v-if="editingUnit">
              <UCheckbox
                v-model="unitForm.isMain"
                :disabled="editingUnit.isMain"
                label="Box principal (onde fica o servidor)"
                :description="editingUnit.isMain ? 'Para mudar, marque outro box como principal.' : undefined"
              />
              <UCheckbox
                v-if="!editingUnit.isMain"
                v-model="unitForm.active"
                label="Ativo"
                description="Para desativar, o box precisa estar sem estoque, sem vendas em andamento e sem caixa aberto."
              />
            </template>
            <UAlert v-if="unitError" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="unitError" />
          </form>
        </template>
        <template #footer>
          <div class="flex w-full justify-end gap-2">
            <UButton label="Cancelar" color="neutral" variant="ghost" @click="unitOpen = false" />
            <UButton type="submit" form="unit-form" label="Salvar" icon="i-lucide-check" :loading="unitSaving" data-testid="unit-save" />
          </div>
        </template>
      </UModal>
    </template>
  </UDashboardPanel>
</template>
