<script setup lang="ts">
import type { components } from '~/types/api'

type Account = components['schemas']['PortalAccount']

// Quem do cliente entra na área do cliente. Cada pessoa tem o próprio login
// (e-mail) e recebe um convite por e-mail para criar a senha.
const props = defineProps<{ customerId: number, canEdit: boolean, suggestedEmail?: string | null, suggestedName?: string | null }>()

const api = useApi()
const toast = useToast()

const { data: accounts, refresh } = await useAsyncData(`portal-accounts-${props.customerId}`, async () => {
  const { data } = await api.GET('/customers/{id}/portal-accounts', { params: { path: { id: props.customerId } } })
  return (data?.items ?? []) as Account[]
})
useRealtime('customers', (ev) => { if (ev.id === props.customerId) refresh() })

const statusLabel: Record<Account['status'], string> = {
  invited: 'Convite enviado', invite_expired: 'Convite vencido', active: 'Ativo', disabled: 'Desativado',
}
const statusColor: Record<Account['status'], 'info' | 'warning' | 'success' | 'neutral'> = {
  invited: 'info', invite_expired: 'warning', active: 'success', disabled: 'neutral',
}

// --- Dar acesso -------------------------------------------------------------------------
const adding = ref(false)
const form = reactive({ name: '', email: '' })
function startAdd() {
  form.name = (accounts.value ?? []).length ? '' : (props.suggestedName ?? '')
  form.email = (accounts.value ?? []).length ? '' : (props.suggestedEmail ?? '')
  adding.value = true
}
const sending = ref(false)
async function add() {
  if (form.name.trim().length < 2) return void toast.add({ title: 'Informe o nome de quem vai entrar', color: 'error' })
  sending.value = true
  const { error } = await api.POST('/customers/{id}/portal-accounts', {
    params: { path: { id: props.customerId } }, body: { name: form.name.trim(), email: form.email.trim() },
  })
  sending.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  adding.value = false
  toast.add({ title: 'Convite enviado', description: `${form.email.trim()} vai receber o link para criar a senha.`, color: 'success' })
  refresh()
}

// --- Reenviar, desativar, reativar ----------------------------------------------------
const busy = ref<number | null>(null)
async function resend(a: Account) {
  busy.value = a.id
  const { error } = await api.POST('/portal-accounts/{id}/invite', { params: { path: { id: a.id } } })
  busy.value = null
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  toast.add({ title: 'Convite reenviado', description: `Os links anteriores para ${a.email} deixaram de valer.`, color: 'success' })
  refresh()
}
async function setActive(a: Account, active: boolean) {
  busy.value = a.id
  const { error } = await api.PUT('/portal-accounts/{id}', {
    params: { path: { id: a.id } }, body: { name: a.name, email: a.email, active, version: a.version },
  })
  busy.value = null
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  toast.add({ title: active ? 'Acesso reativado' : 'Acesso desativado', color: 'success' })
  refresh()
}
const when = (s?: string | null) => (s ? formatDateTime(s) : '')
</script>

<template>
  <UPageCard
    title="Área do cliente"
    description="Quem do cliente pode entrar para ver os preços do dia, as compras e cuidar dos dados de contato."
    variant="subtle"
    data-testid="portal-access"
  >
    <ul v-if="accounts?.length" class="divide-y divide-default">
      <li v-for="a in accounts" :key="a.id" class="flex flex-wrap items-center gap-x-4 gap-y-2 py-3" data-testid="portal-account">
        <div class="min-w-0 flex-1">
          <p class="truncate font-medium text-highlighted">
            {{ a.name }}
          </p>
          <p class="truncate text-sm text-muted">
            {{ a.email }}
          </p>
          <p class="text-xs text-muted">
            <template v-if="a.status === 'invited'">
              Convidado em {{ when(a.invitedAt) }}<template v-if="a.invitedBy">
                por {{ a.invitedBy }}
              </template> · o link vale até {{ when(a.inviteExpiresAt) }}
            </template>
            <template v-else-if="a.status === 'invite_expired'">
              O link venceu sem a senha ser criada: reenvie o convite.
            </template>
            <template v-else-if="a.lastLoginAt">
              Último acesso em {{ when(a.lastLoginAt) }}
            </template>
            <template v-else-if="a.status === 'active'">
              Senha criada, ainda não entrou.
            </template>
          </p>
        </div>
        <UBadge :label="statusLabel[a.status]" :color="statusColor[a.status]" variant="subtle" />
        <div v-if="canEdit" class="flex gap-1">
          <UButton
            v-if="a.status !== 'disabled'"
            :label="a.status === 'active' ? 'Enviar link de senha' : 'Reenviar convite'"
            icon="i-lucide-mail"
            size="xs"
            color="neutral"
            variant="outline"
            :loading="busy === a.id"
            data-testid="portal-resend"
            @click="resend(a)"
          />
          <UButton
            v-if="a.status !== 'disabled'"
            label="Desativar"
            size="xs"
            color="error"
            variant="ghost"
            :disabled="busy === a.id"
            data-testid="portal-disable"
            @click="setActive(a, false)"
          />
          <UButton v-else label="Reativar" size="xs" color="neutral" variant="outline" :loading="busy === a.id" @click="setActive(a, true)" />
        </div>
      </li>
    </ul>
    <p v-else-if="!adding" class="text-sm text-muted">
      Ninguém deste cliente tem acesso ainda.
    </p>

    <div v-if="adding" class="mt-3 grid gap-3 rounded-xl border border-default p-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end" data-testid="portal-add-form">
      <UFormField label="Nome de quem vai entrar">
        <UInput v-model="form.name" class="w-full" data-testid="portal-add-name" />
      </UFormField>
      <UFormField label="E-mail (será o login)">
        <UInput v-model="form.email" type="email" class="w-full" data-testid="portal-add-email" />
      </UFormField>
      <div class="flex gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="adding = false" />
        <UButton label="Enviar convite" icon="i-lucide-send" :loading="sending" data-testid="portal-add-send" @click="add" />
      </div>
    </div>
    <UButton
      v-else-if="canEdit"
      label="Dar acesso"
      icon="i-lucide-user-plus"
      size="sm"
      color="neutral"
      variant="outline"
      class="mt-3"
      data-testid="portal-add"
      @click="startAdd"
    />
  </UPageCard>
</template>
