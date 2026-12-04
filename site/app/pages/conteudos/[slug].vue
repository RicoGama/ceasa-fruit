<script setup lang="ts">
// Página de um guia (texto em utils/guides.ts), conforme o layout do designer.
const route = useRoute()
const guide = guides.find(g => g.slug === route.params.slug && g.sections?.length)
if (!guide) throw createError({ statusCode: 404, statusMessage: 'Guia não encontrado', fatal: true })

const title = `${guide.title} — Irmãos Faisão`
useSeoMeta({
  title,
  description: guide.lead,
  ogTitle: title, ogDescription: guide.lead, ogType: 'article', ogLocale: 'pt_BR', ogImage: guide.image,
})
</script>

<template>
  <article v-if="guide" class="mx-auto max-w-4xl px-5 py-14 sm:px-8 lg:py-20">
    <p class="text-[0.7rem] font-bold uppercase tracking-[0.2em] text-site-rust">
      {{ guide.kicker }}
    </p>
    <h1 class="mt-5 font-display text-4xl font-extrabold leading-[1.05] tracking-tight sm:text-5xl lg:text-6xl">
      {{ guide.title }}
    </h1>
    <p v-if="guide.lead" class="mt-8 max-w-3xl text-lg leading-relaxed text-site-ink/65 sm:text-xl">
      {{ guide.lead }}
    </p>

    <section v-for="s in guide.sections" :key="s.title" class="mt-12">
      <h2 class="font-display text-2xl font-extrabold tracking-tight sm:text-3xl">
        {{ s.title }}
      </h2>
      <p class="mt-4 text-base leading-relaxed text-site-ink/65 sm:text-lg">
        {{ s.text }}
      </p>
    </section>

    <aside class="mt-16 bg-site-paper px-6 py-8 sm:px-10 sm:py-10">
      <p class="font-display text-2xl font-extrabold tracking-tight sm:text-3xl">
        Seu mix pode começar aqui.
      </p>
      <p class="mt-3 text-base text-site-ink/65">
        Selecione os produtos e prepare uma solicitação para a conversa comercial.
      </p>
      <NuxtLink to="/produtos" class="group mt-6 inline-flex items-center gap-10 bg-site-red px-6 py-4 text-sm font-bold text-white transition hover:bg-[#961a23]">
        Explorar catálogo
        <UIcon name="i-lucide-arrow-up-right" class="size-4 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
      </NuxtLink>
    </aside>
  </article>
</template>
