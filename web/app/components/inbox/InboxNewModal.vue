<script setup lang="ts">
import type { InboxOrder } from '~/types'

// Registrar um pedido que chegou por telefone, no balcão, pelo WhatsApp ou
// com o vendedor: o que o cliente pediu, do jeito que pediu, e a foto do
// papel. Quem registra já fica atendendo. O guardanapo acaba aqui.
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ created: [order: InboxOrder, sellNow: boolean] }>()

const api = useApi()
const toast = useToast()

type Source = 'phone' | 'counter' | 'whatsapp' | 'salesperson' | 'other'
const sources: Source[] = ['phone', 'whatsapp', 'counter', 'salesperson', 'other']
const form = reactive({
  source: 'phone' as Source,
  customerId: null as number | null,
  senderName: '',
  senderPhone: '',
  body: '',
})
const files = ref<File[]>([])
const saving = ref(false)
const error = ref('')
const MAX_FILES = 10
const MAX_BYTES = 15 * 1024 * 1024

watch(open, (v) => {
  if (!v) return
  Object.assign(form, { source: 'phone', customerId: null, senderName: '', senderPhone: '', body: '' })
  files.value = []
  error.value = ''
})

const fileInput = useTemplateRef<HTMLInputElement>('fileInput')
function pick(ev: Event) {
  const input = ev.target as HTMLInputElement
  const chosen = [...(input.files ?? [])]
  input.value = ''
  for (const f of chosen) {
    if (f.size > MAX_BYTES) {
      toast.add({ title: `${f.name} tem mais de 15 MB`, color: 'error' })
      continue
    }
    if (files.value.length >= MAX_FILES) {
      toast.add({ title: 'No máximo 10 arquivos', color: 'error' })
      break
    }
    files.value.push(f)
  }
}
const previews = computed(() => files.value.map(f => ({ name: f.name, url: f.type.startsWith('image/') ? URL.createObjectURL(f) : null })))
watch(previews, (_, old) => old?.forEach(p => p.url && URL.revokeObjectURL(p.url)))
onBeforeUnmount(() => previews.value.forEach(p => p.url && URL.revokeObjectURL(p.url)))

async function save(sellNow: boolean) {
  error.value = ''
  if (!form.body.trim() && !files.value.length) {
    error.value = 'Escreva o que o cliente pediu ou tire uma foto do papel'
    return
  }
  saving.value = true
  const chosen = [...files.value]
  const fields = { ...form }
  const { data, error: err } = await api.POST('/inbox', {
    // Vai como formulário (multipart): texto e fotos juntos.
    body: { source: fields.source },
    bodySerializer() {
      const fd = new FormData()
      fd.append('source', fields.source)
      if (fields.customerId) fd.append('customerId', String(fields.customerId))
      if (fields.senderName.trim()) fd.append('senderName', fields.senderName.trim())
      if (fields.senderPhone.trim()) fd.append('senderPhone', onlyDigits(fields.senderPhone))
      if (fields.body.trim()) fd.append('body', fields.body.trim())
      for (const f of chosen) fd.append('files', f, f.name)
      return fd
    },
  })
  saving.value = false
  if (err) {
    error.value = apiErrorMessage(err)
    return
  }
  toast.add({ title: `Pedido nº ${data.id} registrado`, color: 'success' })
  open.value = false
  emit('created', data as InboxOrder, sellNow)
}
</script>

<template>
  <UModal v-model:open="open" title="Registrar pedido" description="O que o cliente pediu, do jeito que pediu. Depois é só lançar a venda." :ui="{ content: 'sm:max-w-xl' }">
    <template #body>
      <form id="inbox-new" class="space-y-4" @submit.prevent="save(false)">
        <UFormField label="Como chegou">
          <div class="flex flex-wrap gap-2">
            <UButton
              v-for="s in sources"
              :key="s"
              :label="inboxSourceLabels[s]"
              :icon="inboxSourceIcons[s]"
              size="sm"
              :color="form.source === s ? 'primary' : 'neutral'"
              :variant="form.source === s ? 'solid' : 'outline'"
              :aria-pressed="form.source === s"
              :data-testid="`inbox-source-${s}`"
              @click="form.source = s"
            />
          </div>
        </UFormField>

        <UFormField label="Cliente" help="Se ainda não tem cadastro, deixe vazio e escreva o nome abaixo">
          <PartySelect v-model="form.customerId" source="customers" placeholder="Buscar cliente" data-testid="inbox-new-customer" />
        </UFormField>
        <div v-if="!form.customerId" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <UFormField label="Nome">
            <UInput v-model="form.senderName" placeholder="Quem pediu" class="w-full" />
          </UFormField>
          <UFormField label="Telefone">
            <UInput v-model="form.senderPhone" inputmode="tel" placeholder="(21) 99999-9999" class="w-full" />
          </UFormField>
        </div>

        <UFormField label="O pedido">
          <UTextarea v-model="form.body" :rows="5" autoresize placeholder="Ex.: 10 cx tomate italiano, 5 cx banana prata, entregar amanhã às 6h" class="w-full" data-testid="inbox-new-body" />
        </UFormField>

        <UFormField label="Fotos e arquivos" help="Foto do papel, PDF ou planilha (até 10, 15 MB cada)">
          <div class="space-y-2">
            <input
              ref="fileInput"
              type="file"
              multiple
              accept="image/*,application/pdf,.xls,.xlsx,.xlsm,.csv,.doc,.docx"
              class="hidden"
              data-testid="inbox-new-files"
              @change="pick"
            >
            <UButton label="Tirar foto ou escolher arquivo" icon="i-lucide-camera" color="neutral" variant="outline" @click="fileInput?.click()" />
            <ul v-if="files.length" class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <li v-for="(p, i) in previews" :key="i" class="flex items-center gap-2 rounded-lg border border-default p-2">
                <img v-if="p.url" :src="p.url" :alt="p.name" class="size-10 shrink-0 rounded object-cover">
                <UIcon v-else name="i-lucide-paperclip" class="size-5 shrink-0 text-muted" />
                <span class="min-w-0 flex-1 truncate text-sm">{{ p.name }}</span>
                <UButton icon="i-lucide-x" size="xs" color="neutral" variant="ghost" :aria-label="`Tirar ${p.name}`" @click="files.splice(i, 1)" />
              </li>
            </ul>
          </div>
        </UFormField>

        <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      </form>
    </template>
    <template #footer>
      <div class="flex w-full flex-wrap justify-end gap-2">
        <UButton label="Cancelar" color="neutral" variant="ghost" @click="open = false" />
        <UButton type="submit" form="inbox-new" label="Registrar" color="neutral" variant="outline" :loading="saving" data-testid="inbox-new-save" />
        <UButton label="Registrar e lançar a venda" icon="i-lucide-shopping-cart" :loading="saving" data-testid="inbox-new-sell" @click="save(true)" />
      </div>
    </template>
  </UModal>
</template>
