<script setup lang="ts">
import { z } from 'zod'
import type { FormSubmitEvent } from '@nuxt/ui'

definePageMeta({ layout: 'auth' })
useHead({ title: 'Área do cliente · CEASA Fruit' })

const portal = usePortalStore()
const route = useRoute()
const errorMessage = ref('')
const loading = ref(false)

const schema = z.object({
  email: z.email('E-mail inválido'),
  password: z.string().min(1, 'Informe a senha'),
})
const state = reactive({ email: '', password: '' })

async function onSubmit(event: FormSubmitEvent<z.output<typeof schema>>) {
  errorMessage.value = ''
  loading.value = true
  try {
    await portal.login(event.data)
    const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/portal') ? route.query.redirect : '/portal'
    await navigateTo(redirect)
  }
  catch (error) {
    errorMessage.value = apiErrorMessage(error)
  }
  finally {
    loading.value = false
  }
}
</script>

<template>
  <div>
    <AuthTitle title="Área do cliente" description="Entre para ver os preços do dia e as suas compras." />

    <UForm :schema="schema" :state="state" class="mt-6 sm:mt-7" @submit="onSubmit">
      <UAlert v-if="errorMessage" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage" class="mb-6" />
      <UFormField name="email" label="E-mail" :ui="authFieldUi">
        <UInput v-model="state.email" type="email" placeholder="seu@email.com" autocomplete="username" size="xl" :ui="authInputUi" />
      </UFormField>
      <UFormField name="password" label="Senha" class="mt-6" :ui="authFieldUi">
        <AuthPasswordInput v-model="state.password" placeholder="Digite sua senha" autocomplete="current-password" />
      </UFormField>
      <div class="mt-4 text-right">
        <ULink to="/portal/esqueci-senha" class="text-sm font-bold text-highlighted hover:underline sm:text-base">
          Esqueci minha senha
        </ULink>
      </div>
      <UButton type="submit" label="Entrar" block :loading="loading" class="mt-9 h-14 rounded-[8px] hover:bg-(--auth-green-dark) text-lg font-bold sm:text-[1.35rem]" />
    </UForm>

    <p class="mt-7 text-center text-base text-muted sm:text-lg">
      Ainda não tem acesso? Peça ao seu vendedor.
    </p>
  </div>
</template>
