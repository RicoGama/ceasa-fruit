// Máscara de dinheiro enquanto a pessoa digita: "1500" → "1.500",
// "1500,5" → "1.500,5". A vírgula separa os centavos (no máximo 2); o ponto
// de milhar o sistema põe sozinho. O ponto do teclado numérico digitado no
// fim vira vírgula. Ao sair do campo, completa os centavos ("1.500,50").

export function maskMoney(raw: string): string {
  let s = raw.replace(/[^\d,.]/g, '')
  // ponto digitado no fim (teclado numérico) quando ainda não há vírgula
  if (s.endsWith('.') && !s.includes(',')) s = `${s.slice(0, -1)},`
  s = s.replace(/\./g, '')
  const comma = s.indexOf(',')
  let int = comma >= 0 ? s.slice(0, comma) : s
  const dec = comma >= 0 ? s.slice(comma + 1).replace(/,/g, '').slice(0, 2) : null
  int = int.replace(/^0+(?=\d)/, '').slice(0, 12)
  if (int === '' && dec !== null) int = '0'
  const grouped = int.replace(/\B(?=(\d{3})+(?!\d))/g, '.')
  return dec === null ? grouped : `${grouped},${dec}`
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

// Onde fica o cursor depois da máscara: depois do mesmo número de dígitos
// (e vírgula) que havia antes dele, para não pular para o fim ao editar no meio.
export function caretAfterMask(raw: string, caret: number, masked: string): number {
  // o ponto do teclado numérico no fim vira vírgula: conta como vírgula
  let head = raw.slice(0, caret)
  if (raw.endsWith('.') && !raw.includes(',') && caret === raw.length) head = `${head.slice(0, -1)},`
  const before = head.replace(/[^\d,]/g, '').length
  if (before === 0) return 0
  let seen = 0
  for (let i = 0; i < masked.length; i++) {
    if (/[\d,]/.test(masked[i]!)) seen++
    if (seen === before) return i + 1
  }
  return masked.length
}
