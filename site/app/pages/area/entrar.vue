<script setup lang="ts">
// Entrar na área do cliente (login próprio do site; não é o do sistema).
definePageMeta({ layout: false })
useHead({ title: 'Entrar · Área do cliente · Irmãos Faisão', meta: [{ name: 'robots', content: 'noindex' }] })

const area = useArea()
const route = useRoute()
const form = reactive({ email: '', password: '' })
const busy = ref(false)
const error = ref('')
onMounted(async () => {
  if (await area.load()) await navigateTo(String(route.query.volta || '/area'))
})
async function submit() {
  error.value = ''
  busy.value = true
  try {
    await area.login(form.email, form.password)
    const back = String(route.query.volta || '/area')
    await navigateTo(back.startsWith('/area') ? back : '/area')
  }
  catch (e: unknown) {
    error.value = (e as { statusMessage?: string, data?: { statusMessage?: string } })?.data?.statusMessage || 'Não foi possível entrar. Tente de novo.'
  }
  busy.value = false
}
</script>

<template>
  <AreaAuthCard title="Área do cliente" subtitle="Entre com o e-mail e a senha do seu acesso.">
    <form class="space-y-4" @submit.prevent="submit">
      <UFormField label="E-mail">
        <UInput v-model="form.email" type="email" autocomplete="email" required class="w-full" size="lg" data-testid="area-email" />
      </UFormField>
      <UFormField label="Senha">
        <UInput v-model="form.password" type="password" autocomplete="current-password" required class="w-full" size="lg" data-testid="area-password" />
      </UFormField>
      <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="error" />
      <UButton type="submit" label="Entrar" block size="lg" :loading="busy" class="bg-site-red text-white hover:bg-site-red/90" data-testid="area-login" />
      <p class="text-center text-sm">
        <NuxtLink to="/area/esqueci-senha" class="text-site-green underline-offset-2 hover:underline">Esqueci a senha</NuxtLink>
      </p>
    </form>
    <template #footer>
      Ainda não tem acesso?
      <NuxtLink to="/area/cadastro" class="font-semibold text-site-green underline-offset-2 hover:underline" data-testid="area-signup-link">Solicite o seu cadastro</NuxtLink>
    </template>
  </AreaAuthCard>
</template>
