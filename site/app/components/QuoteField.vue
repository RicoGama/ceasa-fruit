<script setup lang="ts">
// Campo do formulário da cotação: rótulo ligado ao campo (for/id) e a
// mensagem de erro como descrição (aria-describedby), fora do rótulo.
const props = defineProps<{ label: string, id: string, error?: string }>()
const errorId = computed(() => `${props.id}-erro`)
</script>

<template>
  <div>
    <label :for="id" class="text-sm text-site-ink/85">{{ label }}</label>
    <slot :id="id" :invalid="!!error" :described-by="error ? errorId : undefined" />
    <p v-if="error" :id="errorId" class="mt-1 text-xs text-site-red">
      {{ error }}
    </p>
  </div>
</template>
