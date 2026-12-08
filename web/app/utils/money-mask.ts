// Máscara de dinheiro no estilo banco: os dígitos entram pela direita e os
// centavos aparecem sempre. Digitar 1, 5, 0, 0, 0, 0 mostra 0,01 → 0,15 →
// 1,50 → 15,00 → 150,00 → 1.500,00. Apagar tira o último dígito; apagar
// tudo deixa o campo vazio. Colar "1.500,50" dá 1.500,50. Digitar só zeros
// dá 0,00 (zero é um valor: gaveta vazia, multa dispensada); apagar a partir
// de 0,00 esvazia o campo.

const MAX_DIGITS = 14 // até 999.999.999.999,99

// prev: o texto antes desta digitação (para saber se foi apagar).
export function maskMoney(raw: string, prev = ''): string {
  const all = raw.replace(/\D/g, '')
  if (!all) return ''
  const digits = all.replace(/^0+/, '').slice(0, MAX_DIGITS)
  if (!digits) return raw.length < prev.length ? '' : '0,00'
  const padded = digits.padStart(3, '0')
  const int = padded.slice(0, -2).replace(/\B(?=(\d{3})+(?!\d))/g, '.')
  return `${int},${padded.slice(-2)}`
}

// "1.500,5" → 1500.5; vazio → null.
export function parseMoney(masked: string): number | null {
  if (!masked || !/\d/.test(masked)) return null
  return Number(masked.replace(/\./g, '').replace(',', '.'))
}

// 1500.5 → "1.500,50" (sem o R$, que o campo mostra à esquerda).
export function formatMoneyInput(value: number | null | undefined): string {
  if (value == null || Number.isNaN(value)) return ''
  return value.toLocaleString('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
}
