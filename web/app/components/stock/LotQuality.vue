<script setup lang="ts">
import type { LotDetail } from '~/types'

// Qualidade do lote: em avaliação (fora da venda até liberar), "sai antes"
// pela condição da fruta, fotos (recebimento, avaliação) e o histórico.
const props = defineProps<{ lot: LotDetail, canEdit: boolean }>()
const emit = defineEmits<{ updated: [lot: LotDetail] }>()

const api = useApi()
const toast = useToast()

const mode = ref<'hold' | 'release' | 'priority' | null>(null)
const text = ref('')
const busy = ref(false)
const error = ref('')
watch(() => props.lot.id, () => { mode.value = null })

function start(m: 'hold' | 'release' | 'priority') {
  mode.value = m
  text.value = ''
  error.value = ''
}

const prompts = {
  hold: { title: 'Por que o lote fica em avaliação?', placeholder: 'Ex.: manchas na casca, conferir maturação', button: 'Pôr em avaliação' },
  release: { title: 'O que a avaliação achou?', placeholder: 'Ex.: boa para venda (opcional)', button: 'Liberar para venda' },
  priority: { title: 'Por que este lote sai antes?', placeholder: 'Ex.: amadurecendo rápido', button: 'Marcar para sair antes' },
} as const

async function confirm() {
  const id = props.lot.id
  const t = text.value.trim()
  if (mode.value !== 'release' && !t) return void (error.value = 'Escreva o motivo')
  busy.value = true
  error.value = ''
  const res = mode.value === 'hold'
    ? await api.POST('/stock/lots/{id}/hold', { params: { path: { id } }, body: { reason: t } })
    : mode.value === 'release'
      ? await api.POST('/stock/lots/{id}/release', { params: { path: { id } }, body: { notes: t || undefined } })
      : await api.PUT('/stock/lots/{id}/priority', { params: { path: { id } }, body: { reason: t } })
  busy.value = false
  if (res.error) return void (error.value = apiErrorMessage(res.error))
  const title = mode.value === 'hold' ? 'Lote em avaliação: fora da venda' : mode.value === 'release' ? 'Lote liberado para venda' : 'Lote marcado para sair antes'
  mode.value = null
  emit('updated', res.data as LotDetail)
  toast.add({ title, color: 'success' })
}

async function clearPriority() {
  busy.value = true
  const res = await api.PUT('/stock/lots/{id}/priority', { params: { path: { id: props.lot.id } }, body: { reason: null } })
  busy.value = false
  if (res.error) return void toast.add({ title: apiErrorMessage(res.error), color: 'error' })
  emit('updated', res.data as LotDetail)
  toast.add({ title: 'Lote voltou à ordem normal de saída', color: 'success' })
}

// --- Fotos ------------------------------------------------------------------------------
const fileInput = ref<HTMLInputElement | null>(null)
const uploading = ref(false)
const viewing = ref<number | null>(null)
const photoUrl = (pid: number) => `/api/stock/lots/${props.lot.id}/photos/${pid}`

async function onFiles(ev: Event) {
  const files = [...((ev.target as HTMLInputElement).files ?? [])]
  ;(ev.target as HTMLInputElement).value = ''
  if (!files.length) return
  uploading.value = true
  let last: LotDetail | null = null
  for (const f of files) {
    let blob: Blob
    try {
      blob = await shrinkPhoto(f)
    }
    catch {
      toast.add({ title: `Não foi possível ler ${f.name}`, description: 'Envie uma foto (JPEG, PNG ou do celular).', color: 'error' })
      continue
    }
    const { data, error: err } = await api.POST('/stock/lots/{id}/photos', {
      params: { path: { id: props.lot.id } },
      body: { file: '' } as never,
      bodySerializer() {
        const fd = new FormData()
        fd.append('file', blob, 'foto.jpg')
        return fd
      },
    })
    if (err) {
      toast.add({ title: apiErrorMessage(err), color: 'error' })
      break
    }
    last = data as LotDetail
  }
  uploading.value = false
  if (last) {
    emit('updated', last)
    toast.add({ title: files.length > 1 ? 'Fotos adicionadas' : 'Foto adicionada', color: 'success' })
  }
}

async function removePhoto(pid: number) {
  const { data, error: err } = await api.DELETE('/stock/lots/{id}/photos/{photoId}', { params: { path: { id: props.lot.id, photoId: pid } } })
  if (err) return void toast.add({ title: apiErrorMessage(err), color: 'error' })
  viewing.value = null
  emit('updated', data as LotDetail)
}

const hasBalance = computed(() => Number(props.lot.balance) > 0)
</script>

<template>
  <div class="space-y-3" data-testid="lot-quality">
    <UAlert
      v-if="lot.holdReason"
      color="warning"
      variant="subtle"
      icon="i-lucide-shield-alert"
      title="Em avaliação: fora da venda"
      :description="`${lot.holdReason}${lot.heldBy ? ` · ${lot.heldBy}` : ''}${lot.heldAt ? ` · ${formatDateTime(lot.heldAt)}` : ''}`"
      data-testid="lot-hold-alert"
    />
    <UAlert
      v-if="lot.priorityReason"
      color="info"
      variant="subtle"
      icon="i-lucide-arrow-up-circle"
      title="Sai antes dos outros lotes"
      :description="lot.priorityReason"
      data-testid="lot-priority-alert"
    />

    <div v-if="canEdit" class="flex flex-wrap gap-2">
      <UButton v-if="lot.holdReason" label="Liberar para venda" icon="i-lucide-shield-check" size="sm" color="success" variant="outline" data-testid="lot-release" @click="start('release')" />
      <UButton v-else label="Pôr em avaliação" icon="i-lucide-shield-alert" size="sm" color="warning" variant="outline" :disabled="!hasBalance" data-testid="lot-hold" @click="start('hold')" />
      <UButton v-if="lot.priorityReason" label="Voltar à ordem normal" icon="i-lucide-undo-2" size="sm" color="neutral" variant="ghost" :loading="busy && !mode" data-testid="lot-priority-clear" @click="clearPriority" />
      <UButton v-else label="Sai antes" icon="i-lucide-arrow-up-circle" size="sm" color="neutral" variant="outline" :disabled="!hasBalance" data-testid="lot-priority" @click="start('priority')" />
      <UButton label="Foto" icon="i-lucide-camera" size="sm" color="neutral" variant="outline" :loading="uploading" :disabled="lot.photos >= 20" data-testid="lot-photo-add" @click="fileInput?.click()" />
      <input ref="fileInput" type="file" accept="image/*" capture="environment" multiple class="hidden" data-testid="lot-photo-input" @change="onFiles">
    </div>

    <div v-if="mode" class="space-y-3 rounded-xl border border-default p-3">
      <UFormField :label="prompts[mode].title">
        <UInput v-model="text" :placeholder="prompts[mode].placeholder" maxlength="300" class="w-full" autofocus data-testid="lot-quality-text" @keydown.enter.prevent="confirm" />
      </UFormField>
      <p v-if="mode === 'hold'" class="text-xs text-muted">
        Enquanto estiver em avaliação, o lote não sai em venda nem em transferência, e o saldo dele não conta como disponível.
      </p>
      <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      <div class="flex justify-end gap-2">
        <UButton label="Voltar" color="neutral" variant="ghost" size="sm" @click="mode = null" />
        <UButton :label="prompts[mode].button" size="sm" icon="i-lucide-check" :loading="busy" data-testid="lot-quality-confirm" @click="confirm" />
      </div>
    </div>

    <div v-if="lot.photoList.length" class="grid grid-cols-3 gap-2 sm:grid-cols-4" data-testid="lot-photos">
      <button
        v-for="p in lot.photoList"
        :key="p.id"
        type="button"
        class="aspect-square overflow-hidden rounded-lg border border-default bg-elevated"
        :aria-label="`Foto de ${formatDateTime(p.createdAt)}`"
        @click="viewing = p.id"
      >
        <img :src="photoUrl(p.id)" alt="" loading="lazy" class="size-full object-cover">
      </button>
    </div>

    <UModal :open="viewing !== null" title="Foto do lote" :ui="{ content: 'sm:max-w-3xl' }" @update:open="v => { if (!v) viewing = null }">
      <template #body>
        <template v-for="p in lot.photoList" :key="p.id">
          <div v-if="p.id === viewing" class="space-y-3">
            <img :src="photoUrl(p.id)" :alt="p.caption ?? 'Foto do lote'" class="max-h-[70vh] w-full rounded-lg object-contain">
            <div class="flex flex-wrap items-center justify-between gap-2 text-sm text-muted">
              <span>{{ p.caption ? `${p.caption} · ` : '' }}{{ formatDateTime(p.createdAt) }} · {{ p.createdBy ?? 'Sistema' }}</span>
              <div class="flex gap-2">
                <UButton label="Abrir" icon="i-lucide-external-link" size="sm" color="neutral" variant="ghost" :href="photoUrl(p.id)" target="_blank" />
                <UButton v-if="canEdit" label="Remover" icon="i-lucide-trash" size="sm" color="error" variant="ghost" data-testid="lot-photo-remove" @click="removePhoto(p.id)" />
              </div>
            </div>
          </div>
        </template>
      </template>
    </UModal>

    <ul v-if="lot.events.length" class="space-y-1 text-sm" data-testid="lot-events">
      <li v-for="e in lot.events" :key="e.id" class="text-muted">
        <span class="text-default">{{ lotEventLabels[e.kind] }}</span>
        <template v-if="e.notes">
          · {{ e.notes }}
        </template>
        · {{ formatDateTime(e.createdAt) }} · {{ e.createdBy ?? 'Sistema' }}
      </li>
    </ul>
  </div>
</template>
