<script setup lang="ts">
definePageMeta({ layout: 'dashboard', permission: 'stock.view' })
useHead({ title: 'Cores do dia · CEASA Fruit' })

// Cor do rolo de etiqueta de cada dia da semana. As entradas de mercadoria
// do dia ganham essa cor, que aparece na etiqueta, no estoque e na lista de
// separação. Mudar uma cor vale também para os lotes que já existem.

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('stock.edit'))
const dayColors = useDayColors()

// Segunda primeiro, como a semana de trabalho na CEASA.
const order: Weekday[] = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday', 'sunday']
const rows = reactive(order.map(day => ({ day, name: '', color: '#000000' })))
function fill() {
  for (const r of rows) {
    const c = dayColors.get(r.day)
    r.name = c.name
    r.color = c.bg
  }
}
const { data } = await useAsyncData('day-colors-page', async () => {
  const { data } = await api.GET('/stock/day-colors')
  return data?.items ?? []
})
watch(data, (items) => {
  for (const it of items ?? []) {
    const r = rows.find(x => x.day === it.weekday)
    if (r) Object.assign(r, { name: it.name, color: it.color })
  }
}, { immediate: true })
if (!data.value?.length) fill()

// Sugestões de cor (as dos rolos mais comuns).
const presets = [
  { name: 'vermelho', color: '#dc2626' }, { name: 'azul', color: '#2563eb' }, { name: 'amarelo', color: '#facc15' },
  { name: 'verde', color: '#16a34a' }, { name: 'laranja', color: '#f97316' }, { name: 'roxo', color: '#9333ea' },
  { name: 'rosa', color: '#ec4899' }, { name: 'marrom', color: '#92400e' }, { name: 'cinza', color: '#6b7280' },
  { name: 'branco', color: '#f8fafc' }, { name: 'preto', color: '#111827' },
]
function usePreset(r: typeof rows[number], p: typeof presets[number]) {
  r.color = p.color
  r.name = p.name
}

const repeated = computed(() => {
  const seen = new Map<string, number>()
  for (const r of rows) seen.set(r.color.toLowerCase(), (seen.get(r.color.toLowerCase()) ?? 0) + 1)
  return rows.filter(r => (seen.get(r.color.toLowerCase()) ?? 0) > 1).map(r => weekdayLabels[r.day])
})

const saving = ref(false)
async function save() {
  if (rows.some(r => r.name.trim().length < 2)) return void toast.add({ title: 'Dê um nome a cada cor (ex.: vermelho)', color: 'error' })
  saving.value = true
  const { error } = await api.PUT('/stock/day-colors', {
    body: { items: rows.map(r => ({ weekday: r.day, name: r.name.trim(), color: r.color.toLowerCase() })) },
  })
  saving.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  await dayColors.reload()
  toast.add({ title: 'Cores do dia salvas', color: 'success' })
}
</script>

<template>
  <UDashboardPanel id="day-colors">
    <template #header>
      <AppNavbar>
        <template #right>
          <UButton v-if="canEdit" label="Salvar" icon="i-lucide-check" :loading="saving" data-testid="save-day-colors" @click="save" />
        </template>
      </AppNavbar>
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-3xl space-y-4">
        <p class="text-sm text-muted">
          A cor do rolo de etiqueta de cada dia. As pilhas que entram no dia ganham essa cor, para qualquer pessoa ver de longe há quanto tempo a mercadoria está no box.
          Mudar uma cor vale também para os lotes que já entraram.
        </p>
        <UAlert v-if="repeated.length" color="warning" variant="subtle" icon="i-lucide-triangle-alert" :title="`Cor repetida: ${repeated.join(', ')}`" description="Dias com a mesma cor se confundem no estoque." />

        <UPageCard variant="subtle">
          <ul class="divide-y divide-default">
            <li v-for="r in rows" :key="r.day" class="flex flex-wrap items-center gap-3 py-3" data-testid="day-color-row">
              <span
                class="inline-flex w-28 justify-center rounded-md px-2 py-1 text-sm font-bold"
                :style="{ backgroundColor: r.color, color: textOn(r.color) }"
              >{{ weekdayLabels[r.day] }}</span>
              <input
                v-model="r.color"
                type="color"
                class="h-9 w-12 cursor-pointer rounded border border-default bg-default p-0.5 disabled:cursor-not-allowed"
                :disabled="!canEdit"
                :aria-label="`Cor de ${weekdayLabels[r.day]}`"
              >
              <UInput v-model="r.name" :disabled="!canEdit" placeholder="Nome do rolo" class="w-36" :aria-label="`Nome da cor de ${weekdayLabels[r.day]}`" />
              <div v-if="canEdit" class="flex flex-wrap gap-1">
                <button
                  v-for="p in presets"
                  :key="p.color"
                  type="button"
                  class="size-6 rounded-full border border-default"
                  :style="{ backgroundColor: p.color }"
                  :title="p.name"
                  :aria-label="`${weekdayLabels[r.day]}: ${p.name}`"
                  @click="usePreset(r, p)"
                />
              </div>
            </li>
          </ul>
        </UPageCard>
        <p v-if="!canEdit" class="text-sm text-muted">
          Só quem dá entrada no estoque muda as cores.
        </p>
      </div>
    </template>
  </UDashboardPanel>
</template>
