<script setup lang="ts">
// Campo de dinheiro com máscara enquanto digita (R$ 1.500,50).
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

function onInput(e: Event) {
  const el = e.target as HTMLInputElement
  const raw = el.value
  const masked = maskMoney(raw)
  const caret = caretAfterMask(raw, el.selectionStart ?? raw.length, masked)
  text.value = masked
  el.value = masked // o Vue não repinta se o texto formatado não mudou
  el.setSelectionRange(caret, caret)
  const v = parseMoney(masked)
  if (v !== (model.value ?? null)) model.value = v
}

function onBlur() {
  text.value = formatMoneyInput(parseMoney(text.value))
}
</script>

<template>
  <UInput
    v-bind="$attrs"
    :model-value="text"
    inputmode="decimal"
    autocomplete="off"
    :placeholder="placeholder"
    @input="onInput"
    @blur="onBlur"
  >
    <template #leading>
      <span class="text-sm text-muted">R$</span>
    </template>
  </UInput>
</template>
