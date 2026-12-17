<script setup lang="ts">
// "Minha cotação", conforme o layout do designer: o mix escolhido (com
// quantidade e formato) e os dados da solicitação. O envio guarda a
// solicitação no site; o sistema do box busca e ela cai na caixa de entrada
// de pedidos do comercial. Depois do envio, o resumo fica para baixar.
import { businessTypes, frequencies, interests, quoteUnits, type QuoteItem } from '~/composables/useQuote'

const quote = useQuote()
const c = quote.contact
const step = ref<'form' | 'summary'>('form')
const errors = ref<Record<string, string>>({})
const sending = ref(false)
const sendError = ref('')
const protocol = ref('')
// Campo escondido contra robôs (pessoas não veem nem preenchem).
const website = ref('')

// Interesse acompanha o mix (itens Select, normais ou os dois) até o
// visitante escolher à mão.
watch(() => quote.items.value.map(i => i.select), (sel) => {
  if (c.value.interestSet || !sel.length) return
  const select = sel.some(Boolean)
  const normal = sel.some(x => !x)
  c.value.interest = select && normal ? interests[2] : select ? interests[1] : interests[0]
}, { immediate: true })

const unitOptions = Object.entries(quoteUnits) as [QuoteItem['unit'] & string, string][]
const line = (i: QuoteItem) => i.select ? 'Faisão Select' : 'Portfólio convencional'
const keyOf = (i: QuoteItem) => `${i.id}-${i.select}`

function setQuantity(i: QuoteItem, v: string) {
  const n = Math.floor(Number(v))
  i.quantity = Number.isFinite(n) && n > 0 ? Math.min(n, 99999) : 1
}

const emailOk = (e: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(e)
function validate() {
  const e: Record<string, string> = {}
  if (c.value.company.trim().length < 2) e.company = 'Informe a empresa'
  if (c.value.name.trim().length < 2) e.name = 'Informe o seu nome'
  if (!c.value.phone.trim() && !c.value.email.trim()) e.phone = 'Informe um telefone ou e-mail para o retorno'
  if (c.value.email.trim() && !emailOk(c.value.email.trim())) e.email = 'E-mail inválido'
  if (!quote.items.value.length && !c.value.notes.trim()) e.notes = 'Escolha produtos no catálogo ou descreva o seu interesse aqui'
  errors.value = e
  return !Object.keys(e).length
}

async function send() {
  sendError.value = ''
  if (!validate()) {
    await nextTick()
    document.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
    return
  }
  sending.value = true
  try {
    const v = c.value
    const res = await $fetch<{ id: string }>('/api/quote', {
      method: 'POST',
      body: {
        company: v.company, name: v.name, businessType: v.businessType, city: v.city, phone: v.phone, email: v.email,
        frequency: v.frequency, interest: v.interest, notes: v.notes, website: website.value,
        items: quote.items.value.map(i => ({ id: i.id, name: i.name, select: i.select, quantity: i.quantity ?? 1, unit: i.unit ?? 'box' })),
      },
    })
    protocol.value = res.id
    sentText.value = summary.value.replace('IRMÃOS FAISÃO', `IRMÃOS FAISÃO · Nº ${res.id}`)
  }
  catch (e: unknown) {
    sendError.value = (e as { data?: { statusMessage?: string } })?.data?.statusMessage
      || 'Não foi possível enviar agora. Confira a conexão e tente de novo.'
    sending.value = false
    return
  }
  sending.value = false
  // Enviado: o mix e as observações começam de novo; os dados de contato ficam.
  quote.items.value = []
  c.value.notes = ''
  c.value.interestSet = false
  step.value = 'summary'
  await nextTick()
  document.getElementById('resumo')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

const orNot = (v: string) => v.trim() || 'Não informado'
const sentText = ref('')
const summary = computed(() => {
  const v = c.value
  const lines = [
    'SOLICITAÇÃO DE COTAÇÃO — IRMÃOS FAISÃO',
    '',
    `Empresa: ${orNot(v.company)}`,
    `Contato: ${orNot(v.name)}`,
    `Segmento: ${orNot(v.businessType)}`,
    `Cidade: ${orNot(v.city)}`,
    `Telefone: ${orNot(v.phone)}`,
    `E-mail: ${orNot(v.email)}`,
    `Frequência: ${orNot(v.frequency)}`,
    `Linha: ${orNot(v.interest)}`,
    '',
    'PRODUTOS DE INTERESSE',
    ...(quote.items.value.length
      ? quote.items.value.map(i => `- ${i.name} · ${line(i)} · ${i.quantity ?? 1} × ${quoteUnits[i.unit ?? 'box']}`)
      : ['Nenhum produto selecionado.']),
    '',
    'VOLUME E OBSERVAÇÕES',
    orNot(v.notes),
  ]
  return lines.join('\n')
})

function download() {
  const blob = new Blob([(sentText.value || summary.value) + '\n'], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  const slug = c.value.company.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')
  a.href = url
  a.download = `solicitacao-cotacao${slug ? `-${slug}` : ''}.txt`
  a.click()
  URL.revokeObjectURL(url)
}

const field = 'mt-2 block w-full border bg-white px-4 py-3 text-sm text-site-ink outline-none transition focus:border-site-green focus:ring-1 focus:ring-site-green'
const fieldClass = (k: string) => [field, errors.value[k] ? 'border-site-red' : 'border-black/15']

useSeoMeta({
  title: 'Minha cotação — Irmãos Faisão',
  description: 'Conte sobre o seu negócio e os produtos de interesse para organizar a sua cotação com a Irmãos Faisão.',
  robots: 'noindex',
})
</script>

<template>
  <div>
    <!-- Abertura -->
    <section class="bg-site-paper">
      <div class="mx-auto flex max-w-7xl flex-col gap-8 px-5 py-14 sm:px-8 lg:flex-row lg:items-end lg:justify-between lg:px-10 lg:py-20">
        <div>
          <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
            Conversa comercial
          </p>
          <h1 class="mt-5 font-display text-4xl font-extrabold leading-[1.05] tracking-tight sm:text-5xl lg:text-6xl">
            Vamos organizar<br>
            a sua cotação.
          </h1>
        </div>
        <p class="max-w-sm text-base leading-relaxed text-site-ink/65">
          Conte sobre o seu negócio e os produtos de interesse. Preços, disponibilidade e entrega precisam de alinhamento comercial.
        </p>
      </div>
    </section>

    <section class="mx-auto grid max-w-7xl gap-14 px-5 py-16 sm:px-8 lg:grid-cols-[5fr_8fr] lg:gap-16 lg:px-10 lg:py-24">
      <!-- Seu mix de interesse -->
      <div>
        <h2 class="font-display text-2xl font-extrabold tracking-tight sm:text-3xl">
          Seu mix de interesse
        </h2>
        <ClientOnly>
          <ul v-if="quote.count.value" class="mt-8 divide-y divide-black/10 border-b border-black/10" data-testid="site-quote-items">
            <li v-for="i in quote.items.value" :key="keyOf(i)" class="py-5">
              <div class="flex items-start justify-between gap-4">
                <div>
                  <p class="font-display text-lg font-bold">
                    {{ i.name }}
                  </p>
                  <p v-if="i.select" class="text-xs text-site-rust">
                    Faisão Select
                  </p>
                </div>
                <button type="button" class="text-xs text-site-red hover:underline" :aria-label="`Remover ${i.name}`" @click="quote.remove(i)">
                  Remover
                </button>
              </div>
              <div class="mt-3 grid grid-cols-[7rem_1fr] gap-3">
                <label class="text-xs text-site-ink/80">
                  Quantidade
                  <input
                    type="number"
                    min="1"
                    inputmode="numeric"
                    :value="i.quantity ?? 1"
                    :class="[field, 'mt-1.5 border-black/15 px-3 py-2.5']"
                    data-testid="site-quote-qty"
                    @change="setQuantity(i, ($event.target as HTMLInputElement).value)"
                  >
                </label>
                <label class="text-xs text-site-ink/80">
                  Formato
                  <select v-model="i.unit" :class="[field, 'mt-1.5 border-black/15 px-3 py-2.5']" data-testid="site-quote-unit">
                    <option v-for="[v, l] in unitOptions" :key="v" :value="v">{{ l }}</option>
                  </select>
                </label>
              </div>
            </li>
          </ul>
          <p v-else class="mt-8 bg-site-paper px-6 py-6 text-sm leading-relaxed text-site-ink/65" data-testid="site-quote-empty">
            Você ainda não selecionou produtos. Explore o catálogo ou descreva seu interesse nas observações.
          </p>
          <template #fallback>
            <p class="mt-8 bg-site-paper px-6 py-6 text-sm text-site-ink/65">
              Carregando o seu mix…
            </p>
          </template>
        </ClientOnly>
        <SiteLink to="/produtos" arrow class="mt-6 text-sm font-bold text-site-ink hover:text-site-red">
          Adicionar outros produtos
        </SiteLink>
      </div>

      <!-- Sobre a solicitação / Resumo -->
      <div id="resumo" class="scroll-mt-28">
        <ClientOnly>
          <form v-if="step === 'form'" novalidate data-testid="site-quote-form" @submit.prevent="send">
            <h2 class="font-display text-2xl font-extrabold tracking-tight sm:text-3xl">
              Sobre a solicitação
            </h2>
            <div class="mt-8 grid gap-x-6 gap-y-5 sm:grid-cols-2">
              <QuoteField v-slot="f" id="cot-empresa" label="Empresa" :error="errors.company">
                <input :id="f.id" v-model="c.company" type="text" autocomplete="organization" :class="fieldClass('company')" :aria-invalid="f.invalid" :aria-describedby="f.describedBy">
              </QuoteField>
              <QuoteField v-slot="f" id="cot-nome" label="Seu nome" :error="errors.name">
                <input :id="f.id" v-model="c.name" type="text" autocomplete="name" :class="fieldClass('name')" :aria-invalid="f.invalid" :aria-describedby="f.describedBy">
              </QuoteField>
              <QuoteField v-slot="f" id="cot-tipo" label="Tipo de negócio">
                <select :id="f.id" v-model="c.businessType" :class="fieldClass('businessType')">
                  <option value="">Selecione</option>
                  <option v-for="b in businessTypes" :key="b" :value="b">{{ b }}</option>
                </select>
              </QuoteField>
              <QuoteField v-slot="f" id="cot-cidade" label="Cidade / UF">
                <input :id="f.id" v-model="c.city" type="text" autocomplete="address-level2" placeholder="Ex.: Rio de Janeiro / RJ" :class="fieldClass('city')">
              </QuoteField>
              <QuoteField v-slot="f" id="cot-telefone" label="Telefone" :error="errors.phone">
                <input :id="f.id" v-model="c.phone" type="tel" autocomplete="tel" inputmode="tel" :class="fieldClass('phone')" :aria-invalid="f.invalid" :aria-describedby="f.describedBy">
              </QuoteField>
              <QuoteField v-slot="f" id="cot-email" label="E-mail" :error="errors.email">
                <input :id="f.id" v-model="c.email" type="email" autocomplete="email" :class="fieldClass('email')" :aria-invalid="f.invalid" :aria-describedby="f.describedBy">
              </QuoteField>
              <QuoteField v-slot="f" id="cot-frequencia" label="Frequência desejada">
                <select :id="f.id" v-model="c.frequency" :class="fieldClass('frequency')">
                  <option v-for="o in frequencies" :key="o" :value="o">{{ o }}</option>
                </select>
              </QuoteField>
              <QuoteField v-slot="f" id="cot-interesse" label="Interesse">
                <select :id="f.id" v-model="c.interest" :class="fieldClass('interest')" @change="c.interestSet = true">
                  <option v-for="o in interests" :key="o" :value="o">{{ o }}</option>
                </select>
              </QuoteField>
              <QuoteField v-slot="f" id="cot-obs" label="Volume e observações" :error="errors.notes" class="sm:col-span-2">
                <textarea
                  :id="f.id"
                  v-model="c.notes"
                  rows="5"
                  maxlength="2000"
                  placeholder="Itens adicionais, volumes, unidades e necessidades de entrega"
                  :class="fieldClass('notes')"
                  :aria-invalid="f.invalid"
                  :aria-describedby="f.describedBy"
                />
              </QuoteField>
            </div>
            <div class="absolute -left-[9999px] h-px w-px overflow-hidden" aria-hidden="true">
              <label>Site da empresa <input v-model="website" type="text" name="website" tabindex="-1" autocomplete="off"></label>
            </div>
            <p class="mt-6 text-xs text-site-ink/60">
              A solicitação vai direto para o comercial da Irmãos Faisão, que retorna pelo telefone ou e-mail informado.
            </p>
            <p v-if="sendError" role="alert" class="mt-4 border-l-2 border-site-red bg-site-red/5 px-4 py-3 text-sm text-site-red" data-testid="site-quote-error">
              {{ sendError }}
            </p>
            <button type="submit" :disabled="sending" class="group mt-6 inline-flex items-center gap-3 bg-site-red px-7 py-4 text-sm font-bold text-white transition hover:bg-[#961a23] disabled:opacity-60" data-testid="site-quote-review">
              {{ sending ? 'Enviando…' : 'Enviar solicitação' }}
              <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
            </button>
          </form>

          <div v-else data-testid="site-quote-summary">
            <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
              Solicitação nº {{ protocol }}
            </p>
            <h2 class="mt-3 font-display text-2xl font-extrabold tracking-tight sm:text-3xl">
              Solicitação enviada.
            </h2>
            <p class="mt-4 text-base text-site-ink/65">
              O comercial recebeu o seu pedido de cotação e retorna pelo telefone ou e-mail informado. Guarde o resumo, se quiser.
            </p>
            <pre class="mt-8 whitespace-pre-wrap break-words bg-site-paper px-6 py-7 font-sans text-sm leading-relaxed text-site-ink sm:px-8" data-testid="site-quote-text">{{ sentText }}</pre>
            <div class="mt-8 flex flex-wrap items-center gap-6">
              <button type="button" class="inline-flex items-center gap-2 bg-site-green px-7 py-4 text-sm font-bold text-white transition hover:bg-site-ink" data-testid="site-quote-download" @click="download">
                Baixar solicitação
              </button>
              <SiteLink to="/produtos" arrow class="text-sm font-bold text-site-green hover:text-site-red">
                Fazer outra solicitação
              </SiteLink>
            </div>
          </div>
        </ClientOnly>
      </div>
    </section>
  </div>
</template>
