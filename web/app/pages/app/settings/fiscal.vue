<script setup lang="ts">
import type { FiscalSettings, TaxGroup } from '~/types'

definePageMeta({ layout: 'dashboard', permission: ['fiscal.edit', 'invoices.view'] })
useHead({ title: 'Configuração fiscal · CEASA Fruit' })

// Configuração da emissão de notas (api/internal/fiscal): ambiente, séries,
// CSC da NFC-e e os grupos fiscais com as regras de imposto de cada um.
// As regras iniciais são só um ponto de partida: o contador confere e
// valida cada grupo antes de emitir em produção. A aba SEFAZ mostra se o
// serviço está no ar e inutiliza números que não vão ser usados.

const api = useApi()
const auth = useAuthStore()
const toast = useToast()
const route = useRoute()
const router = useRouter()
const canEdit = computed(() => auth.can('fiscal.edit'))

const tab = ref(route.query.grupo ? 'rules' : route.query.aba === 'sefaz' ? 'sefaz' : 'emission')

// --- SEFAZ -------------------------------------------------------------------------------
type ServiceStatus = { model: number, environment: string, online: boolean, message: string }
const sefazStatus = ref<ServiceStatus[] | null>(null)
const checking = ref(false)
async function checkSefaz() {
  checking.value = true
  const { data, error } = await api.GET('/fiscal/sefaz-status')
  checking.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  sefazStatus.value = (data?.items ?? []) as ServiceStatus[]
}
const { data: inutilizations, refresh: refreshInutilizations } = await useAsyncData('fiscal-inutilizations', async () => {
  const { data } = await api.GET('/fiscal/inutilizations')
  return data?.items ?? []
})
useLiveRefresh('fiscal', refreshInutilizations)
const inut = reactive({ model: 55 as 55 | 65, series: 1, first: null as number | null, last: null as number | null, reason: '' })
const inutError = ref('')
const inutSaving = ref(false)
async function inutilize() {
  inutError.value = ''
  if (!inut.first) return void (inutError.value = 'Informe o número')
  const last = inut.last ?? inut.first
  if (last < inut.first) return void (inutError.value = 'O último número não pode ser menor que o primeiro')
  if (inut.reason.trim().length < 15) return void (inutError.value = 'A justificativa precisa de pelo menos 15 caracteres')
  inutSaving.value = true
  const { error } = await api.POST('/fiscal/inutilizations', { body: { model: inut.model, series: inut.series, first: inut.first, last, reason: inut.reason.trim() } })
  inutSaving.value = false
  if (error) return void (inutError.value = apiErrorMessage(error))
  toast.add({ title: inut.first === last ? `Número ${inut.first} inutilizado` : `Números ${inut.first} a ${last} inutilizados`, color: 'success' })
  Object.assign(inut, { first: null, last: null, reason: '' })
  refreshInutilizations()
}

// --- XML do período (para o contador) ----------------------------------------------------
const monthStart = () => {
  const d = new Date()
  d.setMonth(d.getMonth() - 1, 1)
  return d
}
const isoDay = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
// Padrão: o mês passado inteiro (o que o contador pede todo mês).
const exportFrom = ref(isoDay(monthStart()))
const exportTo = ref(isoDay(new Date(new Date().getFullYear(), new Date().getMonth(), 0)))
const exporting = ref(false)
async function exportXml() {
  if (!exportFrom.value || !exportTo.value) return
  exporting.value = true
  const { data, error } = await api.GET('/fiscal/xml-export', { params: { query: { from: exportFrom.value, to: exportTo.value } }, parseAs: 'blob' })
  exporting.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  const url = URL.createObjectURL(data as Blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `xml-fiscais-${exportFrom.value}-a-${exportTo.value}.zip`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

// --- Emissão -----------------------------------------------------------------------------
const { data: settings, refresh: refreshSettings } = await useAsyncData('fiscal-settings', async () => {
  const { data } = await api.GET('/fiscal/settings')
  return (data ?? null) as FiscalSettings | null
})
const form = reactive({
  environment: 'homologation', nfeSeries: 1, nfceSeries: 1, operationNature: '', additionalInfo: '', cscId: '', csc: '',
  nfeNext: 1, nfceNext: 1, hasTech: false, techCnpj: '', techContact: '', techEmail: '', techPhone: '', qrUrl: '', consultUrl: '',
  danfeCopies: 1, receiptCopies: 1, receiptAutoPrint: true, emailInvoices: true,
})
const changingCsc = ref(false)
function fill(s?: FiscalSettings | null) {
  if (!s) return
  Object.assign(form, {
    environment: s.environment, nfeSeries: s.nfeSeries, nfceSeries: s.nfceSeries, operationNature: s.operationNature,
    additionalInfo: s.additionalInfo ?? '', cscId: s.nfceCscId ?? '', csc: '',
    nfeNext: s.nfeNextNumber, nfceNext: s.nfceNextNumber, hasTech: !!s.techResponsible,
    techCnpj: s.techResponsible?.cnpj ?? '', techContact: s.techResponsible?.contact ?? '',
    techEmail: s.techResponsible?.email ?? '', techPhone: s.techResponsible?.phone ?? '',
    qrUrl: s.nfceQrcodeUrl, consultUrl: s.nfceConsultUrl,
    danfeCopies: s.danfeCopies, receiptCopies: s.receiptCopies, receiptAutoPrint: s.receiptAutoPrint, emailInvoices: s.emailInvoices,
  })
  changingCsc.value = !s.hasNfceCsc
}
watch(settings, s => fill(s), { immediate: true })
// Outra pessoa salvou: recarrega (o que estava sendo digitado se perde só se não houver alteração local).
const dirty = ref(false)
watch(form, () => { dirty.value = true }, { deep: true })
useLiveRefresh('fiscal', async () => {
  if (dirty.value) return
  await refreshSettings()
  await nextTick()
  dirty.value = false
})
onMounted(() => nextTick(() => { dirty.value = false }))

const savingSettings = ref(false)
async function saveSettings(clearCsc = false) {
  const s = settings.value
  if (!s) return
  if (form.operationNature.trim().length < 3) return void toast.add({ title: 'Informe a natureza da operação', color: 'error' })
  const csc = clearCsc ? '' : (changingCsc.value && form.csc.trim() ? form.csc.trim() : undefined)
  savingSettings.value = true
  const { data, error } = await api.PUT('/fiscal/settings', {
    body: {
      environment: form.environment as 'homologation', nfeSeries: form.nfeSeries, nfceSeries: form.nfceSeries,
      operationNature: form.operationNature.trim(), additionalInfo: form.additionalInfo.trim() || undefined,
      nfceCscId: csc ? form.cscId.trim() : undefined, nfceCsc: csc,
      // O próximo número só vai quando muda (e só vale para a série e o ambiente salvos).
      nfeNextNumber: form.nfeNext !== s.nfeNextNumber ? form.nfeNext : undefined,
      nfceNextNumber: form.nfceNext !== s.nfceNextNumber ? form.nfceNext : undefined,
      techResponsible: form.hasTech
        ? { cnpj: form.techCnpj.replace(/\D/g, ''), contact: form.techContact.trim(), email: form.techEmail.trim(), phone: form.techPhone.replace(/\D/g, '') }
        : undefined,
      nfceQrcodeUrl: form.qrUrl.trim() || undefined, nfceConsultUrl: form.consultUrl.trim() || undefined,
      danfeCopies: form.danfeCopies, receiptCopies: form.receiptCopies, receiptAutoPrint: form.receiptAutoPrint, emailInvoices: form.emailInvoices,
      version: s.version,
    },
  })
  savingSettings.value = false
  if (error) return void toast.add({ title: apiErrorSummary(error), color: 'error' })
  settings.value = data as FiscalSettings
  await nextTick()
  dirty.value = false
  toast.add({ title: clearCsc ? 'CSC apagado' : 'Configuração salva', color: 'success' })
}
const environmentItems = [
  { label: 'Homologação (notas de teste, sem valor fiscal)', value: 'homologation' },
  { label: 'Produção (notas valendo)', value: 'production' },
]

// --- Grupos fiscais ----------------------------------------------------------------------
const { data: groups, refresh: refreshGroups } = await useAsyncData('tax-groups', async () => {
  const { data } = await api.GET('/fiscal/tax-groups')
  return (data?.items ?? []) as TaxGroup[]
})
useLiveRefresh('fiscal', refreshGroups)
const editing = ref<TaxGroup | null>(null)
const formOpen = ref(false)
function edit(g: TaxGroup | null) {
  editing.value = g
  formOpen.value = true
}
// ?grupo=ID abre o grupo (atalho das pendências da nota e do histórico).
watch(() => [route.query.grupo, groups.value], () => {
  const id = Number(route.query.grupo)
  const g = id ? groups.value?.find(x => x.id === id) : undefined
  if (g) {
    tab.value = 'rules'
    edit(g)
  }
}, { immediate: true })
watch(formOpen, (v) => { if (!v && route.query.grupo) router.replace({ query: { ...route.query, grupo: undefined } }) })
const unvalidated = computed(() => (groups.value ?? []).filter(g => !g.validatedAt).length)
const destLabel = (d: string) => d === 'internal' ? 'No estado' : 'Outro estado'
</script>

<template>
  <UDashboardPanel id="fiscal-settings">
    <template #header>
      <AppNavbar />
    </template>

    <template #body>
      <div class="mx-auto w-full max-w-4xl space-y-4">
        <UTabs
          v-model="tab"
          :items="[{ label: 'Emissão', value: 'emission', icon: 'i-lucide-send' }, { label: 'Regras de imposto', value: 'rules', icon: 'i-lucide-percent', badge: unvalidated ? { label: String(unvalidated), color: 'warning', variant: 'subtle' } : undefined }, { label: 'SEFAZ', value: 'sefaz', icon: 'i-lucide-radio-tower' }]"
          :content="false"
          class="w-full sm:w-fit"
        />

        <!-- Emissão -->
        <template v-if="tab === 'emission' && settings">
          <UAlert
            v-if="settings.environment === 'homologation'"
            color="warning"
            variant="subtle"
            icon="i-lucide-flask-conical"
            title="Em homologação"
            description="As notas vão para o ambiente de testes da SEFAZ e não têm valor fiscal. Troque para produção só depois do credenciamento e da conferência do contador."
          />
          <UPageCard variant="subtle">
            <form class="grid gap-4 sm:grid-cols-2" data-testid="fiscal-settings-form" @submit.prevent="saveSettings()">
              <UFormField label="Ambiente" class="sm:col-span-2">
                <USelect v-model="form.environment" :items="environmentItems" :disabled="!canEdit" class="w-full" data-testid="fiscal-environment" />
              </UFormField>
              <UFormField label="Série da NF-e" help="Nota para empresas e entregas">
                <UInputNumber v-model="form.nfeSeries" :step-snapping="false" :min="0" :max="999" :disabled="!canEdit" class="w-full" />
              </UFormField>
              <UFormField label="Série da NFC-e" help="Cupom do consumidor no balcão">
                <UInputNumber v-model="form.nfceSeries" :step-snapping="false" :min="0" :max="999" :disabled="!canEdit" class="w-full" />
              </UFormField>
              <UFormField label="Próximo número da NF-e" help="Se já emitia em outro sistema, o seguinte ao último">
                <UInputNumber v-model="form.nfeNext" :step-snapping="false" :min="1" :max="999999999" :disabled="!canEdit" :format-options="{ useGrouping: false }" class="w-full" data-testid="fiscal-nfe-next" />
              </UFormField>
              <UFormField label="Próximo número da NFC-e" help="O número só é usado quando a nota é transmitida">
                <UInputNumber v-model="form.nfceNext" :step-snapping="false" :min="1" :max="999999999" :disabled="!canEdit" :format-options="{ useGrouping: false }" class="w-full" data-testid="fiscal-nfce-next" />
              </UFormField>
              <UFormField label="Natureza da operação" class="sm:col-span-2" required>
                <UInput v-model="form.operationNature" :disabled="!canEdit" class="w-full" placeholder="Venda de mercadoria" data-testid="fiscal-nature" />
              </UFormField>
              <UFormField label="Informações complementares" help="Sai em todas as notas (ex.: texto pedido pelo contador)" class="sm:col-span-2">
                <UTextarea v-model="form.additionalInfo" :disabled="!canEdit" :rows="2" class="w-full" />
              </UFormField>

              <div class="rounded-xl border border-default p-3 sm:col-span-2" data-testid="fiscal-csc">
                <p class="text-sm font-medium text-highlighted">
                  CSC da NFC-e
                </p>
                <p class="text-xs text-muted">
                  Código de segurança do contribuinte, gerado no portal da SEFAZ-RJ. Vai no QR Code do cupom. Fica guardado criptografado e não aparece de novo.
                </p>
                <div v-if="settings.hasNfceCsc && !changingCsc" class="mt-2 flex flex-wrap items-center gap-2">
                  <UBadge color="success" variant="subtle" icon="i-lucide-lock" :label="`Configurado (id ${settings.nfceCscId})`" />
                  <template v-if="canEdit">
                    <UButton label="Trocar" size="xs" color="neutral" variant="outline" @click="changingCsc = true" />
                    <UButton label="Apagar" size="xs" color="error" variant="ghost" @click="saveSettings(true)" />
                  </template>
                </div>
                <div v-else class="mt-2 grid gap-3 sm:grid-cols-[8rem_1fr]">
                  <UFormField label="Id do CSC">
                    <UInput v-model="form.cscId" :disabled="!canEdit" inputmode="numeric" maxlength="6" class="w-full" placeholder="000001" data-testid="fiscal-csc-id" />
                  </UFormField>
                  <UFormField label="CSC">
                    <UInput v-model="form.csc" :disabled="!canEdit" type="password" autocomplete="off" maxlength="36" class="w-full" data-testid="fiscal-csc-token" />
                  </UFormField>
                </div>
              </div>

              <div class="rounded-xl border border-default p-3 sm:col-span-2" data-testid="fiscal-tech">
                <USwitch v-model="form.hasTech" :disabled="!canEdit" label="Informar o responsável técnico" description="Quem fez o sistema. Algumas SEFAZ exigem na nota: confirme com o contador." />
                <div v-if="form.hasTech" class="mt-3 grid gap-3 sm:grid-cols-2">
                  <UFormField label="CNPJ">
                    <UInput v-model="form.techCnpj" :disabled="!canEdit" inputmode="numeric" maxlength="18" class="w-full" />
                  </UFormField>
                  <UFormField label="Contato">
                    <UInput v-model="form.techContact" :disabled="!canEdit" class="w-full" />
                  </UFormField>
                  <UFormField label="E-mail">
                    <UInput v-model="form.techEmail" :disabled="!canEdit" type="email" class="w-full" />
                  </UFormField>
                  <UFormField label="Telefone com DDD">
                    <UInput v-model="form.techPhone" :disabled="!canEdit" inputmode="tel" class="w-full" />
                  </UFormField>
                </div>
              </div>

              <div class="rounded-xl border border-default p-3 sm:col-span-2" data-testid="fiscal-output">
                <p class="text-sm font-medium text-highlighted">
                  Impressão e e-mail
                </p>
                <p class="text-xs text-muted">
                  O DANFE da NF-e sai em A4 na impressora comum; o cupom da NFC-e, na térmica de 80 mm do balcão.
                </p>
                <div class="mt-3 grid gap-3 sm:grid-cols-2">
                  <UFormField label="Vias do DANFE (A4)">
                    <UInputNumber v-model="form.danfeCopies" :min="1" :max="5" :disabled="!canEdit" class="w-full" data-testid="fiscal-danfe-copies" />
                  </UFormField>
                  <UFormField label="Vias do cupom (80 mm)">
                    <UInputNumber v-model="form.receiptCopies" :min="1" :max="5" :disabled="!canEdit" class="w-full" data-testid="fiscal-receipt-copies" />
                  </UFormField>
                  <USwitch v-model="form.receiptAutoPrint" :disabled="!canEdit" class="sm:col-span-2" label="Imprimir o cupom sozinho" description="Quando a NFC-e é autorizada com a tela da nota aberta, o cupom vai direto para a impressora." data-testid="fiscal-auto-print" />
                  <USwitch v-model="form.emailInvoices" :disabled="!canEdit" class="sm:col-span-2" label="Mandar a nota por e-mail ao cliente" description="Ao autorizar, o XML (e o DANFE, na NF-e) vai para o e-mail do cadastro do cliente, se houver." data-testid="fiscal-email-invoices" />
                </div>
              </div>

              <UCollapsible class="sm:col-span-2">
                <UButton label="Endereços da NFC-e na SEFAZ" color="neutral" variant="link" trailing-icon="i-lucide-chevron-down" class="px-0" />
                <template #content>
                  <div class="grid gap-3 pt-2">
                    <UFormField label="Endereço do QR Code" help="Publicado pela SEFAZ do estado (padrão: RJ)">
                      <UInput v-model="form.qrUrl" :disabled="!canEdit" class="w-full" />
                    </UFormField>
                    <UFormField label="Endereço de consulta pela chave" help="Sai impresso no cupom">
                      <UInput v-model="form.consultUrl" :disabled="!canEdit" class="w-full" />
                    </UFormField>
                  </div>
                </template>
              </UCollapsible>

              <div v-if="canEdit" class="flex justify-end gap-2 sm:col-span-2">
                <AuditHistoryButton entity-type="fiscal_settings" :entity-id="1" title="Configuração fiscal" />
                <UButton type="submit" label="Salvar" icon="i-lucide-check" :loading="savingSettings" data-testid="save-fiscal-settings" />
              </div>
            </form>
          </UPageCard>
        </template>

        <!-- SEFAZ -->
        <template v-if="tab === 'sefaz'">
          <UPageCard title="Serviço da SEFAZ" description="Confere se a autorização de NF-e e NFC-e está no ar (com o certificado da empresa)." variant="subtle">
            <div class="flex flex-wrap items-center gap-3">
              <UButton label="Verificar agora" icon="i-lucide-activity" size="sm" color="neutral" variant="outline" :loading="checking" data-testid="sefaz-check" @click="checkSefaz" />
              <template v-for="s in sefazStatus ?? []" :key="s.model">
                <UBadge :label="`${invoiceModelLabels[s.model]}: ${s.online ? 'no ar' : 'fora'}`" :color="s.online ? 'success' : 'error'" variant="subtle" data-testid="sefaz-status" />
              </template>
            </div>
            <ul v-if="sefazStatus" class="mt-2 space-y-0.5 text-xs text-muted">
              <li v-for="s in sefazStatus" :key="s.model">
                {{ invoiceModelLabels[s.model] }} ({{ s.environment === 'production' ? 'produção' : 'homologação' }}): {{ s.message }}
              </li>
            </ul>
          </UPageCard>

          <UPageCard title="XML para o contador" description="Todas as notas, eventos (cancelamento, carta de correção) e inutilizações do período num arquivo ZIP. Os XML ficam guardados no sistema (e no backup) e não podem ser apagados: a lei pede 5 anos." variant="subtle">
            <form class="flex flex-wrap items-end gap-3" data-testid="xml-export" @submit.prevent="exportXml">
              <UFormField label="De">
                <UInput v-model="exportFrom" type="date" data-testid="xml-export-from" />
              </UFormField>
              <UFormField label="Até">
                <UInput v-model="exportTo" type="date" data-testid="xml-export-to" />
              </UFormField>
              <UButton type="submit" label="Baixar ZIP" icon="i-lucide-file-archive" color="neutral" variant="outline" :loading="exporting" data-testid="xml-export-download" />
            </form>
          </UPageCard>

          <UPageCard title="Inutilizar números" description="Números que não vão ser usados (pulados ou de notas rejeitadas que não vão sair). A SEFAZ precisa saber, para a numeração não ficar com buraco." variant="subtle">
            <form v-if="auth.can('invoices.edit')" class="grid grid-cols-2 gap-3 sm:grid-cols-4" data-testid="inutilize-form" @submit.prevent="inutilize">
              <UFormField label="Modelo">
                <USelect v-model="inut.model" :items="[{ label: 'NF-e (55)', value: 55 }, { label: 'NFC-e (65)', value: 65 }]" class="w-full" />
              </UFormField>
              <UFormField label="Série">
                <UInputNumber v-model="inut.series" :min="0" :max="999" class="w-full" />
              </UFormField>
              <UFormField label="Do número">
                <UInputNumber v-model="inut.first" :min="1" class="w-full" data-testid="inutilize-first" />
              </UFormField>
              <UFormField label="Até o número" help="Vazio = só um">
                <UInputNumber v-model="inut.last" :min="1" class="w-full" />
              </UFormField>
              <UFormField label="Justificativa" class="col-span-2 sm:col-span-4">
                <UInput v-model="inut.reason" maxlength="255" class="w-full" placeholder="Ex.: números pulados por falha na emissão" data-testid="inutilize-reason" />
              </UFormField>
              <UAlert v-if="inutError" class="col-span-2 sm:col-span-4" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="inutError" />
              <div class="col-span-2 flex justify-end sm:col-span-4">
                <UButton type="submit" label="Inutilizar na SEFAZ" icon="i-lucide-ban" :loading="inutSaving" data-testid="inutilize-save" />
              </div>
            </form>
            <ul v-if="inutilizations?.length" class="mt-3 divide-y divide-default text-sm" data-testid="inutilizations">
              <li v-for="i in inutilizations" :key="i.id" class="py-1.5">
                <span class="font-medium text-highlighted">{{ invoiceModelLabels[i.model] }} série {{ i.series }}: {{ i.first === i.last ? `nº ${i.first}` : `nº ${i.first} a ${i.last}` }}</span>
                <span class="text-muted"> · {{ new Date(i.createdAt).toLocaleDateString('pt-BR') }} · protocolo {{ i.protocol }}<template v-if="i.createdBy"> · {{ i.createdBy }}</template></span>
                <p class="text-xs text-muted">
                  {{ i.reason }}
                </p>
              </li>
            </ul>
            <p v-else class="mt-3 text-sm text-muted">
              Nenhum número inutilizado.
            </p>
          </UPageCard>
        </template>

        <!-- Regras de imposto -->
        <template v-if="tab === 'rules'">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <p class="text-sm text-muted">
              Cada produto pertence a um grupo fiscal (no cadastro do produto). O grupo diz o CFOP, o CST e as alíquotas da nota.
            </p>
            <UButton v-if="canEdit" label="Novo grupo" icon="i-lucide-plus" size="sm" data-testid="new-tax-group" @click="edit(null)" />
          </div>
          <UAlert
            v-if="unvalidated"
            color="warning"
            variant="subtle"
            icon="i-lucide-triangle-alert"
            :title="unvalidated === 1 ? '1 grupo ainda não validado pelo contador' : `${unvalidated} grupos ainda não validados pelo contador`"
            description="As regras sugeridas são só um ponto de partida. Em produção, a nota só sai com o grupo validado."
          />
          <div class="grid gap-3 md:grid-cols-2">
            <button
              v-for="g in groups"
              :key="g.id"
              type="button"
              class="rounded-xl border border-default bg-default p-4 text-left transition hover:bg-elevated/60"
              data-testid="tax-group-card"
              @click="edit(g)"
            >
              <div class="flex items-start justify-between gap-2">
                <p class="font-medium text-highlighted">
                  {{ g.name }}
                </p>
                <UBadge v-if="g.validatedAt" color="success" variant="subtle" size="sm" icon="i-lucide-badge-check" label="Validado" />
                <UBadge v-else color="warning" variant="subtle" size="sm" label="A validar" />
              </div>
              <p v-if="g.description" class="mt-0.5 line-clamp-2 text-xs text-muted">
                {{ g.description }}
              </p>
              <p class="mt-2 text-xs text-muted">
                {{ g.products === 1 ? '1 produto' : `${g.products} produtos` }}
                <template v-if="g.validatedBy">
                  · conferido por {{ g.validatedBy }}
                </template>
              </p>
              <ul v-if="g.rules.length" class="mt-2 space-y-0.5 font-mono text-xs">
                <li v-for="r in g.rules" :key="r.destination">
                  <span class="font-sans text-muted">{{ destLabel(r.destination) }}:</span>
                  CFOP {{ r.cfop }} · CST {{ r.icmsCst }}<template v-if="Number(r.icmsRate)">
                    · ICMS {{ Number(r.icmsRate).toLocaleString('pt-BR') }}%
                  </template>
                </li>
              </ul>
              <p v-else class="mt-2 text-xs text-error">
                Sem regras: os produtos deste grupo não saem na nota.
              </p>
            </button>
          </div>
        </template>
      </div>

      <FiscalTaxGroupForm v-model:open="formOpen" :group="editing" :can-edit="canEdit" @saved="refreshGroups()" />
    </template>
  </UDashboardPanel>
</template>
