// A solicitação de cotação que o visitante monta no site (guardada no
// aparelho dele). Cada item pode ser o normal ou o Faisão Select, com
// quantidade e formato. Os dados do formulário também ficam guardados, para
// não se perderem se ele sair da página e voltar.
export interface QuoteItem {
  id: number
  name: string
  select: boolean
  quantity?: number
  unit?: QuoteUnit
}

export const quoteUnits = {
  box: 'Caixa',
  kg: 'Quilo',
  unit: 'Unidade',
  dozen: 'Dúzia',
  tray: 'Bandeja',
  pack: 'Pacote',
} as const
export type QuoteUnit = keyof typeof quoteUnits

export const businessTypes = ['Supermercado', 'Hortifruti', 'Atacado / distribuidor', 'Restaurante / food service', 'Outro'] as const
export const frequencies = ['A conversar', 'Diária', 'Algumas vezes por semana', 'Semanal', 'Quinzenal', 'Mensal', 'Compra pontual'] as const
export const interests = ['Portfólio convencional', 'Faisão Select', 'Portfólio convencional e Faisão Select'] as const

export interface QuoteContact {
  company: string
  name: string
  businessType: string
  city: string
  phone: string
  email: string
  frequency: string
  interest: string
  notes: string
  // o visitante escolheu o Interesse à mão (senão, ele acompanha o mix)
  interestSet?: boolean
}

const emptyContact = (): QuoteContact => ({
  company: '', name: '', businessType: '', city: '', phone: '', email: '',
  frequency: 'A conversar', interest: 'Portfólio convencional', notes: '',
})

const KEY = 'faisao-cotacao'
const CONTACT_KEY = 'faisao-cotacao-dados'

function load<T>(key: string, fallback: T): T {
  try {
    const raw = localStorage.getItem(key)
    return raw ? { ...fallback, ...JSON.parse(raw) } : fallback
  }
  catch {
    return fallback
  }
}
function save(key: string, v: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(v))
  }
  catch { /* modo privado ou sem espaço: segue sem guardar */ }
}

export function useQuote() {
  const items = useState<QuoteItem[]>('quote-items', () => [])
  const contact = useState<QuoteContact>('quote-contact', emptyContact)
  const loaded = useState('quote-loaded', () => false)

  if (import.meta.client && !loaded.value) {
    loaded.value = true
    try {
      const list = JSON.parse(localStorage.getItem(KEY) ?? '[]')
      items.value = Array.isArray(list) ? list : []
    }
    catch {
      items.value = []
    }
    contact.value = load(CONTACT_KEY, emptyContact())
    watch(items, v => save(KEY, v), { deep: true })
    watch(contact, v => save(CONTACT_KEY, v), { deep: true })
  }

  const has = (id: number, select = false) => items.value.some(i => i.id === id && i.select === select)
  function toggle(item: QuoteItem) {
    const i = items.value.findIndex(x => x.id === item.id && x.select === item.select)
    if (i >= 0) items.value.splice(i, 1)
    else items.value.push({ quantity: 1, unit: 'box', ...item })
  }
  function remove(item: QuoteItem) {
    items.value = items.value.filter(x => !(x.id === item.id && x.select === item.select))
  }
  return { items, contact, count: computed(() => items.value.length), has, toggle, remove }
}
