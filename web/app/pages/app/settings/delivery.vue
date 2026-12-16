<script setup lang="ts">
import type { components } from '~/types/api'

definePageMeta({ layout: 'dashboard', permission: 'sales.view' })
useHead({ title: 'Entrega e frete · CEASA Fruit' })

// Frete por km: quando o Faisão entrega, a venda cobra a distância de carro
// do box até o cliente × o preço do km. Aqui ficam o preço, as regras e onde
// fica cada box (o ponto de partida).
type Settings = components['schemas']['Settings']
type UnitLoc = components['schemas']['UnitLoc']

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const canEdit = computed(() => auth.can('prices.edit'))

const { data, refresh } = await useAsyncData('delivery-settings-page', async () => {
  const { data } = await api.GET('/delivery/settings')
  return (data ?? null) as Settings | null
})
useLiveRefresh('delivery', refresh)

const form = reactive({
  charge: false,
  pricePerKm: null as number | null,
  roundTrip: false,
  minimumFee: null as number | null,
  freeAbove: null as number | null,
})
function fill(s: Settings | null) {
  if (!s) return
  Object.assign(form, {
    charge: s.enabled,
    pricePerKm: s.pricePerKm != null ? Number(s.pricePerKm) : null,
    roundTrip: s.roundTrip,
    minimumFee: Number(s.minimumFee) || null,
    freeAbove: s.freeAbove != null ? Number(s.freeAbove) : null,
  })
}
watch(data, s => fill(s ?? null), { immediate: true })

const brl = (n: number) => n.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
// Exemplo para conferir a regra: 18 km com pedido de R$ 300.
const example = computed(() => {
  if (!form.charge || !form.pricePerKm) return null
  const km = form.roundTrip ? 36 : 18
  if (form.freeAbove && 300 >= form.freeAbove) return 'Entrega a 18 km com pedido de R$ 300,00: frete grátis.'
  const fee = Math.max(Math.round(form.pricePerKm * km * 100) / 100, form.minimumFee ?? 0)
  return `Entrega a 18 km com pedido de R$ 300,00: ${km} km × ${brl(form.pricePerKm)} = ${brl(fee)}${fee === form.minimumFee ? ' (mínimo)' : ''}.`
})

const saving = ref(false)
async function save() {
  const s = data.value
  if (!s) return
  if (form.charge && (!form.pricePerKm || form.pricePerKm <= 0)) return void toast.add({ title: 'Informe o preço do km', color: 'error' })
  saving.value = true
  const { error } = await api.PUT('/delivery/settings', {
    body: {
      pricePerKm: form.charge && form.pricePerKm ? form.pricePerKm.toFixed(2) : undefined,
      roundTrip: form.roundTrip,
      minimumFee: (form.minimumFee ?? 0).toFixed(2),
      freeAbove: form.freeAbove ? form.freeAbove.toFixed(2) : undefined,
      version: s.version,
    },
  })
  saving.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: isStaleError(error) ? 'warning' : 'error' })
    if (isStaleError(error)) await refresh()
    return
  }
  toast.add({ title: 'Frete salvo', color: 'success' })
  await refresh()
}

// --- Onde fica cada box ----------------------------------------------------------------------
const unitForm = reactive<Record<number, { address: string, coords: string, busy: boolean }>>({})
watch(() => data.value?.units, (units) => {
  for (const u of units ?? []) {
    unitForm[u.id] = { address: u.address ?? '', coords: u.latitude != null ? `${u.latitude}, ${u.longitude}` : '', busy: false }
  }
}, { immediate: true })
// "-22.83, -43.32" (como o Google Maps copia) → latitude e longitude.
function parseCoords(s: string): [number, number] | null {
  const m = s.trim().match(/^(-?\d+(?:[.,]\d+)?)\s*[,;\s]\s*(-?\d+(?:[.,]\d+)?)$/)
  if (!m) return null
  const lat = Number(m[1]!.replace(',', '.'))
  const lng = Number(m[2]!.replace(',', '.'))
  if (Math.abs(lat) > 90 || Math.abs(lng) > 180) return null
  return [lat, lng]
}
async function locate(u: UnitLoc) {
  const f = unitForm[u.id]!
  const address = f.address.trim()
  let lat: number | undefined, lng: number | undefined
  if (f.coords.trim()) {
    const c = parseCoords(f.coords)
    if (!c) return void toast.add({ title: 'Coordenadas inválidas. Cole como no Google Maps: -22.83, -43.32', color: 'error' })
    ;[lat, lng] = c
  }
  else if (!address) return void toast.add({ title: 'Informe o endereço do box', color: 'error' })
  else if (!data.value?.routingConfigured) return void toast.add({ title: 'Sem serviço de mapa: cole as coordenadas do box', color: 'error' })
  f.busy = true
  const { error } = await api.PUT('/delivery/units/{id}', { params: { path: { id: u.id } }, body: { address: address || undefined, latitude: lat, longitude: lng } })
  f.busy = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  toast.add({ title: `Local do ${u.name} salvo`, description: 'As distâncias calculadas a partir dele serão refeitas.', color: 'success' })
  await refresh()
}
const mapUrl = (u: UnitLoc) => `https://www.google.com/maps?q=${u.latitude},${u.longitude}`
</script>

<template>
  <UDashboardPanel id="delivery-settings">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div v-if="data" class="mx-auto w-full max-w-3xl space-y-6">
        <UPageCard title="Frete por km" description="Quando o Faisão entrega, a venda cobra a distância de carro do box até o cliente × o preço do km. Quem vende pode ajustar o valor de uma venda; para menos, conta como desconto (dentro do limite do papel).">
          <form class="space-y-4" data-testid="delivery-form" @submit.prevent="save">
            <USwitch v-model="form.charge" :disabled="!canEdit" label="Cobrar frete nas entregas" data-testid="delivery-charge" />
            <template v-if="form.charge">
              <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
                <UFormField label="Preço do km" required>
                  <MoneyInput v-model="form.pricePerKm" :disabled="!canEdit" placeholder="3,50" class="w-full" data-testid="delivery-price" />
                </UFormField>
                <UFormField label="Frete mínimo" help="Entrega perto não sai por menos">
                  <MoneyInput v-model="form.minimumFee" :disabled="!canEdit" placeholder="0,00" class="w-full" data-testid="delivery-minimum" />
                </UFormField>
                <UFormField label="Frete grátis a partir de" help="Valor do pedido (vazio = nunca)">
                  <MoneyInput v-model="form.freeAbove" :disabled="!canEdit" placeholder="—" class="w-full" data-testid="delivery-free" />
                </UFormField>
              </div>
              <USwitch v-model="form.roundTrip" :disabled="!canEdit" label="Cobrar ida e volta" description="O caminhão volta vazio: cobra o dobro da distância" data-testid="delivery-round-trip" />
              <p v-if="example" class="rounded-lg bg-elevated/50 px-3 py-2 text-sm text-muted" data-testid="delivery-example">
                {{ example }}
              </p>
            </template>
            <div v-if="canEdit" class="flex justify-end">
              <UButton type="submit" label="Salvar" :loading="saving" data-testid="delivery-save" />
            </div>
          </form>
        </UPageCard>

        <UPageCard title="Pontos de saída (os boxes)" description="Cada box é um ponto de saída das entregas. Na venda, quem vende escolhe de qual box sai o caminhão (o padrão é o box da venda); a distância até cada cliente é calculada uma vez por box e guardada no cadastro dele.">
          <UAlert
            v-if="!data.routingConfigured"
            color="warning"
            variant="subtle"
            icon="i-lucide-map-off"
            title="Cálculo automático de distância desligado"
            description="Falta a chave do serviço de mapas no servidor (ROUTING_ORS_KEY). Enquanto isso, quem vende digita os km e pode guardar no cadastro do cliente; aqui, cole as coordenadas do box."
            class="mb-4"
            data-testid="delivery-no-routing"
          />
          <ul class="divide-y divide-default">
            <li v-for="u in data.units" :key="u.id" class="space-y-3 py-4 first:pt-0 last:pb-0" :data-testid="`delivery-unit-${u.id}`">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <p class="font-medium text-highlighted">
                  {{ u.name }}
                </p>
                <UBadge v-if="u.latitude != null" label="Localizado" color="success" variant="subtle" icon="i-lucide-map-pin" />
                <UBadge v-else label="Sem local" color="warning" variant="subtle" icon="i-lucide-map-pin-off" />
              </div>
              <div v-if="unitForm[u.id]" class="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_12rem]">
                <UFormField label="Endereço">
                  <UInput v-model="unitForm[u.id]!.address" :disabled="!canEdit" placeholder="Av. Brasil, 19001, Irajá, Rio de Janeiro - RJ" class="w-full" />
                </UFormField>
                <UFormField label="Coordenadas" help="Opcional: copie do Google Maps">
                  <UInput v-model="unitForm[u.id]!.coords" :disabled="!canEdit" placeholder="-22.83, -43.32" class="w-full" />
                </UFormField>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <UButton
                  v-if="canEdit"
                  :label="unitForm[u.id]?.coords.trim() ? 'Salvar local' : 'Achar no mapa e salvar'"
                  icon="i-lucide-map-pin"
                  size="sm"
                  color="neutral"
                  variant="outline"
                  :loading="unitForm[u.id]?.busy"
                  :data-testid="`delivery-locate-${u.id}`"
                  @click="locate(u)"
                />
                <UButton v-if="u.latitude != null" label="Ver no mapa" icon="i-lucide-external-link" size="sm" color="neutral" variant="ghost" :to="mapUrl(u)" target="_blank" />
              </div>
            </li>
          </ul>
          <div class="mt-4 flex flex-wrap items-center gap-2 border-t border-default pt-4 text-sm text-muted">
            <UIcon name="i-lucide-info" class="size-4" />
            <span class="min-w-0 flex-1">Outro box de onde sai entrega? Cadastre o box e ele aparece aqui para informar o endereço.</span>
            <UButton v-if="auth.can('stock_locations.edit')" label="Cadastrar outro box" icon="i-lucide-plus" size="sm" color="neutral" variant="outline" to="/app/settings/stock-locations" data-testid="delivery-add-box" />
          </div>
        </UPageCard>
      </div>
    </template>
  </UDashboardPanel>
</template>
