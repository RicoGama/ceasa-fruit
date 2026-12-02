<script setup lang="ts">
import { z } from 'zod'
import type { FormSubmitEvent } from '@nuxt/ui'

definePageMeta({ layout: 'auth' })
useHead({ title: 'Criar senha · Área do cliente' })

// Link do convite e do "esqueci a senha": /portal/criar-senha?token=...
const api = useApi()
const toast = useToast()
const route = useRoute()
const errorMessage = ref('')
const loading = ref(false)
const token = computed(() => (typeof route.query.token === 'string' ? route.query.token : ''))

const schema = z.object({
  password: z.string().min(8, 'A senha precisa de pelo menos 8 caracteres').max(128),
  confirm: z.string(),
}).refine(v => v.password === v.confirm, { path: ['confirm'], message: 'As senhas não conferem' })
const state = reactive({ password: '', confirm: '' })

async function onSubmit(event: FormSubmitEvent<z.output<typeof schema>>) {
  errorMessage.value = ''
  loading.value = true
  const { error } = await api.POST('/portal/auth/password/reset', { body: { token: token.value, password: event.data.password } })
  loading.value = false
  if (error) return void (errorMessage.value = apiErrorMessage(error))
  toast.add({ title: 'Senha criada', description: 'Agora entre com o seu e-mail e a senha.', color: 'success' })
  await navigateTo('/portal/entrar')
}
</script>

<template>
  <div v-if="!token">
    <AuthTitle title="Link incompleto" description="Abra o link exatamente como chegou no e-mail, ou peça um novo." />
    <UButton label="Pedir novo link" to="/portal/esqueci-senha" block class="mt-10 h-14 rounded-[8px] hover:bg-(--auth-green-dark) text-lg font-bold" />
  </div>
  <div v-else>
    <AuthTitle title="Criar sua senha" description="Escolha a senha da sua área do cliente." />
    <UForm :schema="schema" :state="state" class="mt-6 sm:mt-7" @submit="onSubmit">
      <UAlert v-if="errorMessage" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage" class="mb-6">
        <template v-if="errorMessage.includes('expirou')" #actions>
          <UButton label="Pedir novo link" to="/portal/esqueci-senha" size="xs" color="error" variant="outline" />
        </template>
      </UAlert>
      <UFormField name="password" label="Senha" hint="Pelo menos 8 caracteres" :ui="{ ...authFieldUi, hint: 'text-sm text-muted' }">
        <AuthPasswordInput v-model="state.password" placeholder="Digite a senha" autocomplete="new-password" />
      </UFormField>
      <UFormField name="confirm" label="Repita a senha" class="mt-6" :ui="authFieldUi">
        <AuthPasswordInput v-model="state.confirm" placeholder="Digite de novo" autocomplete="new-password" />
      </UFormField>
      <UButton type="submit" label="Criar senha" block :loading="loading" class="mt-9 h-14 rounded-[8px] hover:bg-(--auth-green-dark) text-lg font-bold sm:text-xl" />
    </UForm>
  </div>
</template>
