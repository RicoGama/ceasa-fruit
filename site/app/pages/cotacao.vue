<script setup lang="ts">
// Revisar a solicitação de cotação. O envio para o comercial (formulário com
// os dados da empresa) chega na próxima etapa.
const quote = useQuote()
useSeoMeta({ title: 'Minha cotação — Irmãos Faisão', robots: 'noindex' })
</script>

<template>
  <section class="mx-auto max-w-3xl px-5 py-14 sm:px-8">
    <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
      Minha cotação
    </p>
    <h1 class="mt-4 font-display text-4xl font-extrabold tracking-tight">
      Itens da sua solicitação
    </h1>
    <ClientOnly>
      <ul v-if="quote.count.value" class="mt-8 divide-y divide-black/10 border-y border-black/10" data-testid="site-quote-items">
        <li v-for="i in quote.items.value" :key="`${i.id}-${i.select}`" class="flex items-center justify-between gap-4 py-4">
          <div>
            <p class="font-display text-lg font-bold">
              {{ i.name }}
            </p>
            <p v-if="i.select" class="text-xs text-site-rust">
              Faisão Select
            </p>
          </div>
          <button type="button" class="text-xs text-site-ink/70 underline-offset-2 hover:text-site-red hover:underline" @click="quote.remove(i)">
            Tirar
          </button>
        </li>
      </ul>
      <p v-else class="mt-8 text-sm text-site-ink/65">
        Nenhum item ainda.
      </p>
    </ClientOnly>
    <div class="mt-8 flex flex-wrap gap-4">
      <NuxtLink to="/produtos" class="border border-black/15 px-5 py-3 text-sm font-medium hover:border-site-green">
        Continuar escolhendo
      </NuxtLink>
      <span class="bg-site-paper px-5 py-3 text-sm text-site-ink/70">O envio da solicitação ao comercial chega em breve.</span>
    </div>
  </section>
</template>
