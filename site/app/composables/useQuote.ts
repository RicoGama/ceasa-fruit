// A solicitação de cotação que o visitante monta no site (guardada no
// aparelho dele até enviar). Cada item pode ser o normal ou o Faisão Select.
export interface QuoteItem {
  id: number
  name: string
  select: boolean
}

const KEY = 'faisao-cotacao'

export function useQuote() {
  const items = useState<QuoteItem[]>('quote-items', () => [])
  const loaded = useState('quote-loaded', () => false)

  if (import.meta.client && !loaded.value) {
    loaded.value = true
    try {
      items.value = JSON.parse(localStorage.getItem(KEY) ?? '[]')
    }
    catch {
      items.value = []
    }
    watch(items, (v) => {
      try {
        localStorage.setItem(KEY, JSON.stringify(v))
      }
      catch { /* modo privado ou sem espaço: segue sem guardar */ }
    }, { deep: true })
  }

  const has = (id: number, select = false) => items.value.some(i => i.id === id && i.select === select)
  function toggle(item: QuoteItem) {
    const i = items.value.findIndex(x => x.id === item.id && x.select === item.select)
    if (i >= 0) items.value.splice(i, 1)
    else items.value.push(item)
  }
  function remove(item: QuoteItem) {
    items.value = items.value.filter(x => !(x.id === item.id && x.select === item.select))
  }
  return { items, count: computed(() => items.value.length), has, toggle, remove }
}
