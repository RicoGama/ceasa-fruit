<script setup lang="ts">
// Moldura das telas de acesso da área do cliente (entrar, solicitar
// cadastro, criar a senha, esqueci a senha), no layout do designer: foto à
// esquerda e o formulário à direita, sem o menu do site. No celular, a foto
// vira uma faixa no topo.
withDefaults(defineProps<{ title: string, subtitle?: string, eyebrow?: string }>(), { eyebrow: 'Acesso para compradores' })
</script>

<template>
  <div class="area-auth min-h-dvh bg-site-paper font-sans text-site-ink antialiased lg:grid lg:grid-cols-2">
    <!-- Foto -->
    <div class="relative h-40 overflow-hidden sm:h-56 lg:sticky lg:top-0 lg:h-dvh">
      <img
        src="/site/frutas-caixotes.webp"
        alt="Maçãs, peras e uvas frescas em caixotes de madeira"
        class="absolute inset-0 size-full object-cover"
        fetchpriority="high"
      >
      <div class="absolute inset-0 bg-gradient-to-t from-black/25 to-transparent lg:hidden" />
    </div>

    <!-- Formulário -->
    <div class="flex flex-col px-5 py-8 sm:px-10 lg:min-h-dvh lg:px-16 lg:py-10 xl:px-24">
      <NuxtLink to="/" class="w-fit" aria-label="Irmãos Faisão — voltar ao site">
        <img src="/logo.webp" alt="Irmãos Faisão Frutícola" class="h-12 w-auto sm:h-14">
      </NuxtLink>

      <div class="my-auto w-full max-w-md py-10 lg:py-8">
        <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
          {{ eyebrow }}
        </p>
        <h1 class="mt-4 font-display text-4xl font-extrabold leading-[1.05] tracking-tight sm:text-5xl lg:text-6xl">
          {{ title }}
        </h1>
        <p v-if="subtitle" class="mt-5 text-base leading-relaxed text-site-ink/70">
          {{ subtitle }}
        </p>
        <div class="mt-8">
          <slot />
        </div>
        <div v-if="$slots.footer" class="mt-8 border-t border-black/10 pt-6 text-sm text-site-ink/70">
          <slot name="footer" />
        </div>
      </div>

      <NuxtLink to="/" class="w-fit text-sm text-site-ink/60 hover:text-site-red">
        ← Voltar ao site
      </NuxtLink>
    </div>
  </div>
</template>

<style scoped>
/* Campos e botões das telas de acesso no estilo do site (quadrados, borda
   fina, verde no foco), também nos componentes da biblioteca. */
.area-auth :deep(input:not([type='checkbox']):not([type='radio'])),
.area-auth :deep(textarea),
.area-auth :deep(button[role='combobox']) {
  border-radius: 0;
  background: #fff;
  box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.15);
}
.area-auth :deep(input:not([type='checkbox']):not([type='radio']):focus),
.area-auth :deep(textarea:focus),
.area-auth :deep(button[role='combobox']:focus-visible) {
  box-shadow: inset 0 0 0 2px var(--color-site-green);
}
.area-auth :deep(label) {
  font-weight: 700;
}
.area-auth :deep(button[type='submit']) {
  border-radius: 0;
}
</style>
