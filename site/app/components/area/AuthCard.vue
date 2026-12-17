<script setup lang="ts">
// Moldura das telas de entrar, criar a senha e esqueci a senha.
defineProps<{ title: string, subtitle?: string }>()
</script>

<template>
  <div class="flex min-h-dvh items-center justify-center bg-site-foot px-4 py-10 font-sans text-site-ink antialiased">
    <div class="w-full max-w-md">
      <NuxtLink to="/" class="mb-6 flex justify-center" aria-label="Irmãos Faisão — site">
        <img src="/logo.webp" alt="Irmãos Faisão Frutícola" class="h-16 w-auto">
      </NuxtLink>
      <div class="rounded-2xl border border-black/5 bg-white p-6 shadow-sm sm:p-8">
        <h1 class="font-display text-2xl font-bold">
          {{ title }}
        </h1>
        <p v-if="subtitle" class="mt-1 text-sm text-site-ink/70">
          {{ subtitle }}
        </p>
        <div class="mt-6">
          <slot />
        </div>
      </div>
      <p v-if="$slots.footer" class="mt-4 text-center text-sm text-site-ink/60">
        <slot name="footer" />
      </p>
      <p class="mt-6 text-center text-sm">
        <NuxtLink to="/" class="text-site-ink/60 hover:text-site-red">← Voltar ao site</NuxtLink>
      </p>
    </div>
  </div>
</template>
