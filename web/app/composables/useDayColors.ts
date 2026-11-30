// Cores do dia das etiquetas (Administração → Cores do dia). Carregadas uma
// vez e guardadas para todas as telas; o layout recarrega quando alguém muda.
// Enquanto não chegam, valem as cores padrão (weekdayColors).
export type Weekday = keyof typeof weekdayLabels
export interface DayColor { bg: string, text: string, name: string }

// Texto branco ou escuro, o que tiver mais contraste com a cor de fundo.
export function textOn(hex: string) {
  const n = Number.parseInt(hex.slice(1), 16)
  const lum = (0.299 * ((n >> 16) & 255) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255
  return lum > 0.6 ? '#1f2937' : '#ffffff'
}

export function useDayColors() {
  const colors = useState<Record<Weekday, DayColor> | null>('day-colors', () => null)
  const loading = useState('day-colors-loading', () => false)

  async function reload() {
    loading.value = true
    const { data } = await useApi().GET('/stock/day-colors')
    loading.value = false
    if (!data) return
    const out = { ...weekdayColors }
    for (const c of data.items) out[c.weekday] = { bg: c.color, text: textOn(c.color), name: c.name }
    colors.value = out
  }
  if (!colors.value && !loading.value && import.meta.client) reload()

  const get = (day: string): DayColor => (colors.value ?? weekdayColors)[day as Weekday] ?? weekdayColors.sunday
  return { colors, get, reload }
}
