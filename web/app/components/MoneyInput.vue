<script setup lang="ts">
// Campo de dinheiro com máscara enquanto digita, no estilo banco (R$ 1.500,50).
//   <MoneyInput v-model="valor" placeholder="Preço" aria-label="Preço" />
// v-model é o número em reais (ou null quando vazio), como o UInputNumber
// que ele substitui. Outros atributos (aria-label, data-testid, color,
// highlight, disabled, size...) vão para o campo.
defineOptions({ inheritAttrs: false })
const model = defineModel<number | null | undefined>({ default: null })
defineProps<{ placeholder?: string }>()

const text = ref(formatMoneyInput(model.value))
// Valor mudou por fora (ex.: preço sugerido): mostra formatado, a não ser que
// seja o mesmo que já está sendo digitado.
watch(model, (v) => {
  if ((v ?? null) !== parseMoney(text.value)) text.value = formatMoneyInput(v)
})

// Os dígitos entram pela direita (estilo banco): o cursor fica sempre no fim.
function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  const masked = maskMoney(el.value, text.value)
  text.value = masked
  el.value = masked // o Vue não repinta se o texto formatado não mudou
  el.setSelectionRange(masked.length, masked.length)
  const v = parseMoney(masked)
  if (v !== (model.value ?? null)) model.value = v
}

// Clicar no meio do valor joga o cursor para o fim, onde a digitação acontece.
function toEnd(e: Event) {
  const el = e.target as HTMLInputElement
  if (el.selectionStart === el.selectionEnd) el.setSelectionRange(el.value.length, el.value.length)
}
</script>

<template>
  <UInput
    v-bind="$attrs"
    :model-value="text"
    inputmode="numeric"
    autocomplete="off"
    :placeholder="placeholder"
    @input="onInput"
    @click="toEnd"
  >
    <template #leading>
      <span class="text-sm text-muted">R$</span>
    </template>
  </UInput>
</template>
