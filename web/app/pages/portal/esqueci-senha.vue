<script setup lang="ts">
import { z } from 'zod'
import type { FormSubmitEvent } from '@nuxt/ui'

definePageMeta({ layout: 'auth' })
useHead({ title: 'Esqueci minha senha · Área do cliente' })

const api = useApi()
const sent = ref(false)
const loading = ref(false)
const errorMessage = ref('')
const schema = z.object({ email: z.email('E-mail inválido') })
const state = reactive({ email: '' })

async function onSubmit(event: FormSubmitEvent<z.output<typeof schema>>) {
  errorMessage.value = ''
  loading.value = true
  const { error } = await api.POST('/portal/auth/password/forgot', { body: event.data })
  loading.value = false
  if (error) return void (errorMessage.value = apiErrorMessage(error))
  sent.value = true // a resposta é igual exista o e-mail ou não
}
</script>

<template>
  <div v-if="sent">
    <AuthTitle
      title="Verifique seu e-mail"
      description="Se esse e-mail tiver acesso à área do cliente, enviamos um link para criar uma nova senha. Ele vale por 1 hora. Confira também a caixa de spam."
    />
    <UButton label="Voltar" to="/portal/entrar" block class="mt-10 h-14 rounded-[8px] hover:bg-(--auth-green-dark) text-lg font-bold" />
  </div>
  <div v-else>
    <AuthTitle title="Esqueci minha senha" description="Informe o e-mail do seu acesso e enviaremos um link para criar uma nova senha." />
    <UForm :schema="schema" :state="state" class="mt-6 sm:mt-7" @submit="onSubmit">
      <UAlert v-if="errorMessage" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage" class="mb-6" />
      <UFormField name="email" label="E-mail" :ui="authFieldUi">
        <UInput v-model="state.email" type="email" placeholder="seu@email.com" autocomplete="username" size="xl" :ui="authInputUi" />
      </UFormField>
      <UButton type="submit" label="Enviar link" block :loading="loading" class="mt-9 h-14 rounded-[8px] hover:bg-(--auth-green-dark) text-lg font-bold sm:text-xl" />
    </UForm>
    <p class="mt-7 text-center text-base text-muted sm:text-lg">
      Lembrou?
      <ULink to="/portal/entrar" class="font-bold text-highlighted hover:underline">Entrar</ULink>
    </p>
  </div>
</template>
