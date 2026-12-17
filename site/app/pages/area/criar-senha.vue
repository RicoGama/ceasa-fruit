<script setup lang="ts">
// Criar a senha (convite) ou trocar (esqueci a senha), com o link do e-mail.
definePageMeta({ layout: false })
useHead({ title: 'Criar senha · Área do cliente · Irmãos Faisão', meta: [{ name: 'robots', content: 'noindex' }] })

const route = useRoute()
const token = String(route.query.token ?? '')
const form = reactive({ password: '', confirm: '' })
const busy = ref(false)
const error = ref('')
const done = ref(false)
async function submit() {
  error.value = ''
  if (form.password.length < 8) return void (error.value = 'A senha precisa ter pelo menos 8 caracteres.')
  if (form.password !== form.confirm) return void (error.value = 'As duas senhas não conferem.')
  busy.value = true
  try {
    await $fetch('/api/area/password/create', { method: 'POST', body: { token, password: form.password } })
    done.value = true
  }
  catch (e: unknown) {
    error.value = (e as { data?: { statusMessage?: string } })?.data?.statusMessage || 'Não foi possível salvar a senha.'
  }
  busy.value = false
}
</script>

<template>
  <AreaAuthCard title="Criar a senha" subtitle="Escolha a senha do seu acesso à área do cliente.">
    <div v-if="done" class="space-y-4 text-center" data-testid="area-password-done">
      <p>Senha salva. Agora é só entrar.</p>
      <UButton label="Entrar" to="/area/entrar" block size="lg" class="bg-site-green py-3.5 font-bold text-white hover:bg-site-ink" />
    </div>
    <UAlert v-else-if="!token" color="error" variant="subtle" title="Link incompleto" description="Abra o link que chegou no seu e-mail ou peça um novo." />
    <form v-else class="space-y-4" @submit.prevent="submit">
      <UFormField label="Nova senha" help="Pelo menos 8 caracteres.">
        <UInput v-model="form.password" type="password" autocomplete="new-password" required class="w-full" size="lg" data-testid="area-new-password" />
      </UFormField>
      <UFormField label="Repita a senha">
        <UInput v-model="form.confirm" type="password" autocomplete="new-password" required class="w-full" size="lg" data-testid="area-new-password-2" />
      </UFormField>
      <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      <UButton type="submit" label="Salvar a senha" block size="lg" :loading="busy" class="bg-site-green py-3.5 font-bold text-white hover:bg-site-ink" data-testid="area-save-password" />
    </form>
  </AreaAuthCard>
</template>
