<script setup lang="ts">
// Link do site institucional. Sem destino (página ainda não feita), vira
// texto com o mesmo visual e o aviso "Em breve", em vez de um link quebrado.
defineProps<{ to?: string, arrow?: boolean }>()
</script>

<template>
  <NuxtLink v-if="to" :to="to" class="group inline-flex items-center gap-2">
    <slot />
    <UIcon v-if="arrow" name="i-lucide-arrow-up-right" class="size-3.5 shrink-0 transition group-hover:-translate-y-0.5 group-hover:translate-x-0.5" />
  </NuxtLink>
  <span v-else class="inline-flex cursor-default items-center gap-2" title="Em breve">
    <slot />
    <UIcon v-if="arrow" name="i-lucide-arrow-up-right" class="size-3.5 shrink-0" />
  </span>
</template>
