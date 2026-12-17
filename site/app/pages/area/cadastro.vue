<script setup lang="ts">
// "Solicite o seu cadastro": quem ainda não tem acesso à área do cliente
// pede aqui. O comercial confere no sistema (o acesso dá os preços de cada
// cliente) e, liberado, chega o convite por e-mail para criar a senha.
definePageMeta({ layout: false })
useHead({ title: 'Solicitar cadastro · Área do cliente · Irmãos Faisão', meta: [{ name: 'robots', content: 'noindex' }] })

const businessTypes = ['Supermercado', 'Hortifruti / quitanda', 'Atacado / distribuidor', 'Restaurante / food service', 'Feirante', 'Outro']
const form = reactive({
  document: '', legalName: '', tradeName: '', contactName: '', email: '', phone: '',
  city: '', businessType: '', message: '', website: '',
})
const busy = ref(false)
const error = ref('')
const done = ref(false)

const digits = computed(() => form.document.replace(/\D/g, ''))
const isCompany = computed(() => digits.value.length > 11)
// Máscara de CPF (000.000.000-00) ou CNPJ (00.000.000/0000-00) enquanto digita.
function maskDocument(v: string) {
  const d = v.replace(/\D/g, '').slice(0, 14)
  form.document = d.length <= 11
    ? d.replace(/(\d{3})(\d)/, '$1.$2').replace(/(\d{3})(\d)/, '$1.$2').replace(/(\d{3})(\d{1,2})$/, '$1-$2')
    : d.replace(/^(\d{2})(\d)/, '$1.$2').replace(/^(\d{2})\.(\d{3})(\d)/, '$1.$2.$3').replace(/\.(\d{3})(\d)/, '.$1/$2').replace(/(\d{4})(\d)/, '$1-$2')
}

async function submit() {
  error.value = ''
  if (![11, 14].includes(digits.value.length)) return void (error.value = 'Informe o CPF (11 dígitos) ou o CNPJ (14 dígitos).')
  busy.value = true
  try {
    await $fetch('/api/area/signup', { method: 'POST', body: { ...form, document: digits.value } })
    done.value = true
  }
  catch (e: unknown) {
    error.value = (e as { data?: { statusMessage?: string } })?.data?.statusMessage || 'Não foi possível enviar agora. Tente de novo.'
  }
  busy.value = false
}

const field = 'w-full'
</script>

<template>
  <AreaAuthCard title="Solicitar cadastro" subtitle="Para clientes e empresas que querem comprar da Irmãos Faisão. O comercial confere os dados e libera o acesso.">
    <div v-if="done" class="space-y-4 text-center" data-testid="area-signup-done">
      <UIcon name="i-lucide-mail-check" class="mx-auto size-10 text-site-green" />
      <p class="font-semibold">
        Pedido recebido.
      </p>
      <p class="text-sm text-site-ink/70">
        O nosso comercial vai conferir os dados. Quando o acesso for liberado, chega um e-mail em <strong>{{ form.email }}</strong> com o link para criar a sua senha.
      </p>
      <UButton label="Voltar para o login" to="/area/entrar" block size="lg" color="neutral" variant="outline" />
    </div>
    <form v-else class="space-y-4" novalidate @submit.prevent="submit">
      <UFormField :label="isCompany ? 'CNPJ' : 'CNPJ ou CPF'" required>
        <UInput :model-value="form.document" inputmode="numeric" placeholder="00.000.000/0000-00" :class="field" size="lg" data-testid="signup-document" @update:model-value="maskDocument(String($event))" />
      </UFormField>
      <UFormField :label="isCompany || !digits ? 'Razão social' : 'Nome completo'" required>
        <UInput v-model="form.legalName" autocomplete="organization" :class="field" size="lg" maxlength="150" data-testid="signup-legal" />
      </UFormField>
      <UFormField v-if="isCompany" label="Nome fantasia">
        <UInput v-model="form.tradeName" :class="field" size="lg" maxlength="150" />
      </UFormField>
      <UFormField label="Seu nome" required>
        <UInput v-model="form.contactName" autocomplete="name" :class="field" size="lg" maxlength="120" data-testid="signup-name" />
      </UFormField>
      <div class="grid gap-4 sm:grid-cols-2">
        <UFormField label="E-mail" required help="Será o seu login.">
          <UInput v-model="form.email" type="email" autocomplete="email" :class="field" size="lg" maxlength="150" data-testid="signup-email" />
        </UFormField>
        <UFormField label="Telefone / WhatsApp" required>
          <UInput v-model="form.phone" type="tel" autocomplete="tel" inputmode="tel" :class="field" size="lg" maxlength="20" data-testid="signup-phone" />
        </UFormField>
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <UFormField label="Cidade / UF">
          <UInput v-model="form.city" autocomplete="address-level2" placeholder="Rio de Janeiro / RJ" :class="field" size="lg" maxlength="80" />
        </UFormField>
        <UFormField label="Tipo de negócio">
          <USelect v-model="form.businessType" :items="businessTypes" placeholder="Selecione" :class="field" size="lg" />
        </UFormField>
      </div>
      <UFormField label="Mensagem" help="Opcional. Ex.: já compro no box com o vendedor Fulano.">
        <UTextarea v-model="form.message" :rows="3" :class="field" maxlength="1000" />
      </UFormField>
      <div class="absolute -left-[9999px] h-px w-px overflow-hidden" aria-hidden="true">
        <label>Site da empresa <input v-model="form.website" type="text" tabindex="-1" autocomplete="off"></label>
      </div>
      <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" data-testid="signup-error" />
      <UButton type="submit" label="Enviar pedido de cadastro" block size="lg" :loading="busy" class="bg-site-green py-3.5 font-bold text-white hover:bg-site-ink" data-testid="signup-submit" />
    </form>
    <template #footer>
      Já tem acesso? <NuxtLink to="/area/entrar" class="font-semibold text-site-green underline-offset-2 hover:underline">Entrar</NuxtLink>
    </template>
  </AreaAuthCard>
</template>
