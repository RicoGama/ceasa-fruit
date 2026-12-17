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
  <AreaAuthCard title="Área do cliente" subtitle="Entre para ver os preços do dia, montar a sua cotação e acompanhar os seus pedidos.">
    <form class="space-y-5" @submit.prevent="submit">
      <div>
        <label for="area-email" class="block text-sm font-bold">E-mail</label>
        <input
          id="area-email"
          v-model="form.email"
          type="email"
          autocomplete="email"
          required
          placeholder="compras@suaempresa.com.br"
          class="mt-2 block w-full border border-black/15 bg-white px-4 py-3.5 text-base text-site-ink outline-none transition placeholder:text-site-ink/35 focus:border-site-green focus:ring-1 focus:ring-site-green"
          data-testid="area-email"
        >
      </div>
      <div>
        <div class="flex items-baseline justify-between gap-3">
          <label for="area-password" class="block text-sm font-bold">Senha</label>
          <NuxtLink to="/area/esqueci-senha" class="text-xs text-site-ink/60 underline-offset-2 hover:text-site-green hover:underline">Esqueci a senha</NuxtLink>
        </div>
        <input
          id="area-password"
          v-model="form.password"
          type="password"
          autocomplete="current-password"
          required
          class="mt-2 block w-full border border-black/15 bg-white px-4 py-3.5 text-base text-site-ink outline-none transition focus:border-site-green focus:ring-1 focus:ring-site-green"
          data-testid="area-password"
        >
      </div>
      <p v-if="error" role="alert" class="border-l-2 border-site-red bg-site-red/5 px-4 py-3 text-sm text-site-red" data-testid="area-login-error">
        {{ error }}
      </p>
      <button
        type="submit"
        :disabled="busy"
        class="group flex w-full items-center justify-center gap-2 bg-site-green px-6 py-4 text-sm font-bold text-white transition hover:bg-site-ink disabled:opacity-60"
        data-testid="area-login"
      >
        {{ busy ? 'Entrando…' : 'Entrar' }}
        <span v-if="!busy" aria-hidden="true" class="transition group-hover:translate-x-0.5">→</span>
      </button>
      <p class="text-center">
        <NuxtLink to="/produtos" class="text-sm font-semibold text-site-green underline underline-offset-4 hover:text-site-red">
          Continuar sem cadastro →
        </NuxtLink>
      </p>
    </form>
    <template #footer>
      Ainda não tem acesso?
      <NuxtLink to="/area/cadastro" class="font-semibold text-site-green underline-offset-2 hover:underline" data-testid="area-signup-link">Solicite o seu cadastro</NuxtLink>
      e o nosso comercial libera depois de conferir os dados.
    </template>
  </AreaAuthCard>
</template>
