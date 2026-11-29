<script setup lang="ts">
import type { BankListStatus, FinancialInstitution } from '~/types'

definePageMeta({ layout: 'dashboard', permission: 'company.edit' })
useHead({ title: 'Bancos · CEASA Fruit' })

// Lista de instituições financeiras do Banco Central (bancos, cooperativas,
// instituições de pagamento). É dela que as contas bancárias e os cheques
// escolhem o banco. O servidor atualiza sozinho toda semana (api/internal/bank).

const api = useApi()
const toast = useToast()

// --- Situação da lista ------------------------------------------------------------------
const { data: status, refresh: refreshStatus } = await useAsyncData('banks-status', async () => {
  const { data } = await api.GET('/financial-institutions-sync')
  return (data ?? null) as BankListStatus | null
})

// A última tentativa falhou depois do último sucesso? (sem internet, por exemplo)
const lastAttemptFailed = computed(() => {
  const s = status.value
  if (!s?.lastError || !s.lastAttemptAt) return false
  return !s.lastSuccessAt || new Date(s.lastAttemptAt) > new Date(s.lastSuccessAt)
})

const updating = ref(false)
async function updateNow() {
  updating.value = true
  const { data, error } = await api.POST('/financial-institutions-sync')
  updating.value = false
  if (error) {
    toast.add({ title: apiErrorMessage(error), color: 'warning' })
    await refreshStatus()
    return
  }
  status.value = data as BankListStatus
  toast.add({ title: 'Lista de bancos atualizada', color: 'success' })
  await refresh()
}

// --- Busca ---------------------------------------------------------------------------------
const search = ref('')
const debouncedSearch = ref('')
let searchTimer: ReturnType<typeof setTimeout> | undefined
watch(search, (value) => {
  clearTimeout(searchTimer)
  searchTimer = setTimeout(() => { debouncedSearch.value = value.trim() }, 250)
})
onScopeDispose(() => clearTimeout(searchTimer))
const includeUnlisted = ref(false)

const { data, pending, refresh } = await useAsyncData('banks', async () => {
  const { data } = await api.GET('/financial-institutions', {
    params: { query: { search: debouncedSearch.value || undefined, includeUnlisted: includeUnlisted.value, limit: 100 } },
  })
  return (data?.items ?? []) as FinancialInstitution[]
}, { watch: [debouncedSearch, includeUnlisted] })

const items = computed(() => data.value ?? [])
</script>

<template>
  <UDashboardPanel id="banks">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-6">
        <UPageCard
          title="Lista do Banco Central"
          description="Bancos, cooperativas e instituições de pagamento. As contas bancárias e os cheques escolhem o banco daqui."
        >
          <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
            <div class="text-sm">
              <p class="font-medium text-highlighted">
                {{ status?.institutions ?? '—' }} instituições
              </p>
              <p class="text-muted">
                <template v-if="status?.lastSuccessAt">
                  Atualizada em {{ formatDateTime(status.lastSuccessAt) }}. O servidor confere toda semana.
                </template>
                <template v-else>
                  Lista que veio na instalação.
                </template>
              </p>
            </div>
            <UButton label="Atualizar agora" icon="i-lucide-refresh-cw" color="neutral" variant="outline" :loading="updating" @click="updateNow" />
          </div>
          <UAlert
            v-if="lastAttemptFailed"
            class="mt-4"
            color="warning"
            variant="subtle"
            icon="i-lucide-wifi-off"
            title="A última atualização não deu certo"
            :description="`Tentativa em ${formatDateTime(status!.lastAttemptAt!)}. O sistema segue com a lista que já tem e tenta de novo sozinho.`"
          />
        </UPageCard>

        <UPageCard>
          <div class="flex flex-col gap-3 sm:flex-row sm:items-center">
            <UInput
              v-model="search"
              icon="i-lucide-search"
              placeholder="Código (341), nome ou ISPB"
              class="w-full sm:max-w-sm"
              :loading="pending"
              autofocus
            />
            <UCheckbox v-model="includeUnlisted" label="Mostrar as que saíram da lista" />
          </div>

          <ul v-if="items.length" class="mt-4 divide-y divide-default">
            <li v-for="b in items" :key="b.ispb" class="flex items-start gap-3 py-3">
              <span class="w-12 shrink-0 rounded-md bg-elevated px-2 py-1 text-center font-mono text-sm font-semibold text-highlighted">
                {{ b.code ?? '—' }}
              </span>
              <div class="min-w-0 flex-1">
                <p class="font-medium text-highlighted break-words">
                  {{ b.name }}
                </p>
                <p class="text-xs text-muted">
                  {{ b.shortName }} · ISPB {{ b.ispb }}
                </p>
              </div>
              <UBadge v-if="!b.listed" label="Saiu da lista" color="neutral" variant="subtle" class="shrink-0" />
            </li>
          </ul>
          <p v-else-if="!pending" class="mt-6 text-center text-sm text-muted">
            Nenhuma instituição encontrada.
          </p>
          <p v-if="items.length === 100" class="mt-3 text-center text-xs text-muted">
            Mostrando as 100 primeiras. Digite para filtrar.
          </p>
        </UPageCard>
      </div>
    </template>
  </UDashboardPanel>
</template>
