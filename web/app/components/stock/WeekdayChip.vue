<script setup lang="ts">
// A cor do dia da entrada do lote, igual à da etiqueta da pilha.
//   <StockWeekdayChip weekday="monday" />
const props = defineProps<{ weekday: string, size?: 'sm' | 'md' }>()
const day = computed(() => props.weekday as keyof typeof weekdayLabels)
</script>

<template>
  <span
    class="inline-flex shrink-0 items-center rounded-md font-semibold"
    :class="size === 'md' ? 'px-2 py-0.5 text-sm' : 'px-1.5 py-px text-xs'"
    :style="{ backgroundColor: weekdayColors[day]?.bg, color: weekdayColors[day]?.text }"
    :title="`Entrada de ${weekdayLabels[day]?.toLowerCase()} (etiqueta ${weekdayColors[day]?.name})`"
  >{{ weekdayLabels[day] ?? weekday }}</span>
</template>
