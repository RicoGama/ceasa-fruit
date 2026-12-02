<script setup lang="ts">
import type { City } from '~/types'
import type { components } from '~/types/api'

definePageMeta({ layout: 'portal' })
useHead({ title: 'Meus dados · Área do cliente' })

type Profile = components['schemas']['PortalProfile']

// O cliente cuida do contato e do endereço. Documento, razão social e
// inscrição estadual mexem na nota fiscal: quem muda é o box.
const api = useApi()
const toast = useToast()
const portal = usePortalStore()

const { data: profile, refresh } = await useAsyncData('portal-profile', async () => {
  const { data } = await api.GET('/portal/profile')
  return (data ?? null) as Profile | null
})

const form = reactive({ email: '', phone: '', whatsapp: '', postalCode: '', street: '', number: '', complement: '', district: '', city: null as City | null })
function fill(p?: Profile | null) {
  if (!p) return
  Object.assign(form, {
    email: p.email ?? '', phone: formatPhone(p.phone), whatsapp: formatPhone(p.whatsapp), postalCode: formatPostalCode(p.postalCode),
    street: p.street ?? '', number: p.number ?? '', complement: p.complement ?? '', district: p.district ?? '',
    city: p.cityId ? { id: p.cityId, name: p.cityName ?? '', state: p.state ?? '' } : null,
  })
}
watch(profile, p => fill(p), { immediate: true })

const saving = ref(false)
async function save() {
  const p = profile.value
  if (!p) return
  const opt = (v: string) => v.trim() || undefined
  const cep = form.postalCode.replace(/\D/g, '')
  if (cep && cep.length !== 8) return void toast.add({ title: 'CEP com 8 números', color: 'error' })
  saving.value = true
  const { data, error } = await api.PUT('/portal/profile', {
    body: {
      email: opt(form.email), phone: opt(form.phone), whatsapp: opt(form.whatsapp), postalCode: cep || undefined,
      street: opt(form.street), number: opt(form.number), complement: opt(form.complement), district: opt(form.district),
      cityId: form.city?.id, version: p.version,
    },
  })
  saving.value = false
  if (error) {
    if ((error as { status?: number }).status === 409) await refresh()
    return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  }
  profile.value = data as Profile
  toast.add({ title: 'Dados salvos', color: 'success' })
}
</script>

<template>
  <div v-if="profile" class="mx-auto max-w-2xl space-y-5">
    <h1 class="text-2xl font-bold text-highlighted">
      Meus dados
    </h1>

    <UPageCard variant="subtle" title="Identificação" data-testid="portal-identity">
      <dl class="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
        <div>
          <dt class="text-muted">
            {{ profile.personType === 'company' ? 'Razão social' : 'Nome' }}
          </dt>
          <dd class="font-medium text-highlighted">
            {{ profile.legalName }}
          </dd>
        </div>
        <div v-if="profile.tradeName">
          <dt class="text-muted">
            Nome fantasia
          </dt>
          <dd class="font-medium text-highlighted">
            {{ profile.tradeName }}
          </dd>
        </div>
        <div v-if="profile.document">
          <dt class="text-muted">
            {{ profile.document.length === 11 ? 'CPF' : 'CNPJ' }}
          </dt>
          <dd class="font-medium text-highlighted">
            {{ formatDocument(profile.document) }}
          </dd>
        </div>
        <div v-if="profile.stateRegistration">
          <dt class="text-muted">
            Inscrição estadual
          </dt>
          <dd class="font-medium text-highlighted">
            {{ profile.stateRegistration }}
          </dd>
        </div>
      </dl>
      <p class="mt-3 text-xs text-muted">
        Estes dados saem na nota fiscal. Para mudar, fale com a {{ portal.me?.company }}.
      </p>
    </UPageCard>

    <UPageCard variant="subtle" title="Contato e endereço de entrega">
      <form class="grid gap-4 sm:grid-cols-2" data-testid="portal-profile-form" @submit.prevent="save">
        <UFormField label="E-mail" class="sm:col-span-2" help="Para notas e avisos. O seu login continua o mesmo.">
          <UInput v-model="form.email" type="email" autocomplete="email" class="w-full" data-testid="profile-email" />
        </UFormField>
        <UFormField label="Telefone">
          <UInput v-model="form.phone" inputmode="tel" autocomplete="tel" class="w-full" data-testid="profile-phone" />
        </UFormField>
        <UFormField label="WhatsApp">
          <UInput v-model="form.whatsapp" inputmode="tel" class="w-full" />
        </UFormField>
        <UFormField label="CEP">
          <UInput v-model="form.postalCode" inputmode="numeric" maxlength="9" autocomplete="postal-code" class="w-full" data-testid="profile-cep" />
        </UFormField>
        <UFormField label="Município">
          <CityInput v-model="form.city" portal data-testid="profile-city" />
        </UFormField>
        <UFormField label="Rua" class="sm:col-span-2">
          <UInput v-model="form.street" autocomplete="address-line1" class="w-full" data-testid="profile-street" />
        </UFormField>
        <UFormField label="Número">
          <UInput v-model="form.number" class="w-full" data-testid="profile-number" />
        </UFormField>
        <UFormField label="Complemento">
          <UInput v-model="form.complement" class="w-full" />
        </UFormField>
        <UFormField label="Bairro" class="sm:col-span-2">
          <UInput v-model="form.district" class="w-full" data-testid="profile-district" />
        </UFormField>
        <div class="flex justify-end sm:col-span-2">
          <UButton type="submit" label="Salvar" icon="i-lucide-check" :loading="saving" data-testid="profile-save" />
        </div>
      </form>
    </UPageCard>
  </div>
</template>
