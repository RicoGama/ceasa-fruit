<script setup lang="ts">
// "Esqueci a senha": o pedido vai para o sistema, que manda o e-mail com o link.
definePageMeta({ layout: false })
useHead({ title: 'Esqueci a senha · Área do cliente · Irmãos Faisão', meta: [{ name: 'robots', content: 'noindex' }] })

const email = ref('')
const busy = ref(false)
const sent = ref(false)
async function submit() {
  busy.value = true
  await $fetch('/api/area/password/forgot', { method: 'POST', body: { email: email.value } }).catch(() => {})
  busy.value = false
  sent.value = true
}
</script>

<template>
  <AreaAuthCard title="Esqueci a senha" subtitle="Mandamos um link para você criar uma senha nova.">
    <div v-if="sent" class="space-y-4 text-center" data-testid="area-forgot-sent">
      <p>Se o e-mail tiver acesso, o link chega em alguns minutos. Confira também a caixa de spam.</p>
      <UButton label="Voltar para entrar" to="/area/entrar" color="neutral" variant="outline" block />
    </div>
    <form v-else class="space-y-4" @submit.prevent="submit">
      <UFormField label="E-mail">
        <UInput v-model="email" type="email" autocomplete="email" required class="w-full" size="lg" data-testid="area-forgot-email" />
      </UFormField>
      <UButton type="submit" label="Mandar o link" block size="lg" :loading="busy" class="bg-site-green py-3.5 font-bold text-white hover:bg-site-ink" />
      <p class="text-center text-sm">
        <NuxtLink to="/area/entrar" class="text-site-green underline-offset-2 hover:underline">Voltar para entrar</NuxtLink>
      </p>
    </form>
  </AreaAuthCard>
</template>
