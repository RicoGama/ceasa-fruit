<script setup lang="ts">
import type { CustomerStore } from '~/types'

// Lojas do cliente (rede de supermercados): o número da loja na rede, o nome
// e, se a loja tem CNPJ próprio, o cadastro dela (a venda e a nota do mapa
// saem no nome dela). As lojas também nascem sozinhas ao gravar um mapa.
const props = defineProps<{ customerId: number, canEdit: boolean }>()
const emit = defineEmits<{ count: [n: number] }>()

const api = useApi()
const toast = useToast()

const { data, refresh } = useAsyncData(`customer-stores-${props.customerId}`, async () => {
  const { data } = await api.GET('/customers/{id}/stores', { params: { path: { id: props.customerId } } })
  return (data?.items ?? []) as CustomerStore[]
})
watch(data, d => emit('count', (d ?? []).filter(s => s.active).length), { immediate: true })
useLiveRefresh('customers', refresh)

const open = ref(false)
const editing = ref<CustomerStore | null>(null)
const saving = ref(false)
const form = reactive({ code: '', name: '', billingCustomerId: null as number | null, address: '', notes: '', active: true })
function openNew() {
  editing.value = null
  Object.assign(form, { code: '', name: '', billingCustomerId: null, address: '', notes: '', active: true })
  open.value = true
}
function openEdit(s: CustomerStore) {
  editing.value = s
  Object.assign(form, { code: s.code, name: s.name, billingCustomerId: s.billingCustomerId ?? null, address: s.address ?? '', notes: s.notes ?? '', active: s.active })
  open.value = true
}
async function save() {
  if (!form.code.trim() || !form.name.trim()) return void toast.add({ title: 'Informe o número e o nome da loja', color: 'error' })
  saving.value = true
  const body = {
    code: form.code.trim(), name: form.name.trim(), billingCustomerId: form.billingCustomerId ?? undefined,
    address: form.address.trim() || undefined, notes: form.notes.trim() || undefined,
  }
  const { error } = editing.value
    ? await api.PUT('/customers/{id}/stores/{storeId}', {
        params: { path: { id: props.customerId, storeId: editing.value.id } },
        body: { ...body, active: form.active, version: editing.value.version },
      })
    : await api.POST('/customers/{id}/stores', { params: { path: { id: props.customerId } }, body })
  saving.value = false
  if (error) return void toast.add({ title: apiErrorMessage(error), color: 'error' })
  toast.add({ title: editing.value ? 'Loja alterada' : 'Loja cadastrada', color: 'success' })
  open.value = false
  await refresh()
}
</script>

<template>
  <div class="mx-auto w-full max-w-4xl space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <p class="text-sm text-muted">
        Para cliente com várias lojas (rede). Usadas no mapa de pedido por lojas: uma venda por loja.
      </p>
      <UButton v-if="canEdit" label="Adicionar loja" icon="i-lucide-plus" data-testid="store-add" @click="openNew" />
    </div>
    <UEmpty
      v-if="!data?.length"
      icon="i-lucide-store"
      title="Nenhuma loja"
      description="As lojas aparecem sozinhas quando um mapa deste cliente é importado. Também dá para cadastrar aqui."
    />
    <ul v-else class="divide-y divide-default overflow-hidden rounded-2xl border border-default bg-default" data-testid="store-list">
      <li v-for="s in data" :key="s.id" class="flex items-center gap-3 p-4" :class="!s.active && 'opacity-60'">
        <span class="flex h-9 min-w-12 shrink-0 items-center justify-center rounded-lg bg-elevated px-2 text-sm font-semibold text-highlighted">{{ s.code }}</span>
        <div class="min-w-0 flex-1">
          <p class="truncate font-medium text-highlighted">
            {{ s.name }}
            <UBadge v-if="!s.active" label="inativa" color="neutral" variant="subtle" size="sm" />
          </p>
          <p class="truncate text-xs text-muted">
            {{ s.billingName ? `Nota no nome de ${s.billingName}` : 'Nota no nome do cliente' }}<template v-if="s.address">
              · {{ s.address }}
            </template>
          </p>
        </div>
        <UButton v-if="canEdit" icon="i-lucide-pencil" color="neutral" variant="ghost" :aria-label="`Editar ${s.name}`" @click="openEdit(s)" />
      </li>
    </ul>

    <UModal v-model:open="open" :title="editing ? `Loja ${editing.code}` : 'Nova loja'">
      <template #body>
        <form id="store-form" class="space-y-4" @submit.prevent="save">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-[8rem_minmax(0,1fr)]">
            <UFormField label="Número na rede" required>
              <UInput v-model="form.code" placeholder="63" class="w-full" data-testid="store-code" />
            </UFormField>
            <UFormField label="Nome" required>
              <UInput v-model="form.name" placeholder="Vicente de Carvalho" class="w-full" data-testid="store-name" />
            </UFormField>
          </div>
          <UFormField label="Cadastro próprio (filial com CNPJ)" help="Vazio = a venda e a nota saem no nome do cliente">
            <PartySelect v-model="form.billingCustomerId" source="customers" :current="editing?.billingCustomerId ? { id: editing.billingCustomerId, name: editing.billingName ?? '' } : null" placeholder="Buscar o cadastro da filial" />
          </UFormField>
          <UFormField label="Endereço de entrega">
            <UInput v-model="form.address" class="w-full" />
          </UFormField>
          <UFormField label="Observações">
            <UTextarea v-model="form.notes" :rows="2" placeholder="Ex.: recebe até as 7h, doca 2" class="w-full" />
          </UFormField>
          <USwitch v-if="editing" v-model="form.active" label="Loja ativa" />
        </form>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
          <UButton type="submit" form="store-form" label="Salvar" :loading="saving" data-testid="store-save" />
        </div>
      </template>
    </UModal>
  </div>
</template>
