// Área do cliente: quem está logado e a cotação sendo montada. A sessão é
// um cookie da VPS (o site); a cotação fica no aparelho (por conta) até enviar.

export interface AreaOffer { unitKind: 'stock' | 'kg' | 'packaging', packagingId: number | null, unitLabel: string, price: string | null }
export interface AreaProduct { id: number, name: string, category: string, available: boolean, prices: AreaOffer[], select?: { available: boolean, prices: AreaOffer[] } }
export interface AreaMe {
  account: { id: number, name: string, email: string }
  customer: { id: number, name: string, tradeName: string | null }
  company: string
  stores: { id: number, code: string, name: string }[]
  cashOnly: boolean
  updatedAt: string | null
}
export interface CartItem {
  productId: number, productName: string, line: 'conventional' | 'select', unitKind: AreaOffer['unitKind'], packagingId: number | null
  unitLabel: string, price: string | null, quantity: number
}
type ItemKey = Pick<CartItem, 'productId' | 'unitKind' | 'packagingId' | 'line'>
const keyOf = (i: ItemKey) => `${i.line}/${i.productId}/${i.unitKind}/${i.packagingId ?? 0}`

export function useArea() {
  const me = useState<AreaMe | null>('area-me', () => null)
  const loaded = useState('area-loaded', () => false)
  const items = useState<CartItem[]>('area-cart', () => [])
  const storeId = useState<number | null>('area-store', () => null)

  const storageKey = computed(() => me.value ? `faisao-area-${me.value.account.id}` : '')
  function restore() {
    if (!import.meta.client || !storageKey.value) return
    try {
      const saved = JSON.parse(localStorage.getItem(storageKey.value) ?? '{}')
      items.value = Array.isArray(saved.items) ? saved.items : []
      storeId.value = saved.storeId ?? null
    }
    catch {
      items.value = []
    }
  }
  function persist() {
    if (!import.meta.client || !storageKey.value) return
    try {
      localStorage.setItem(storageKey.value, JSON.stringify({ items: items.value, storeId: storeId.value }))
    }
    catch { /* aparelho sem espaço ou modo privado: segue sem guardar */ }
  }

  async function load() {
    try {
      me.value = await $fetch<AreaMe>('/api/area/me')
    }
    catch {
      me.value = null
    }
    loaded.value = true
    restore()
    return me.value
  }
  async function login(email: string, password: string) {
    me.value = await $fetch<AreaMe>('/api/area/login', { method: 'POST', body: { email, password } })
    loaded.value = true
    restore()
  }
  async function logout() {
    await $fetch('/api/area/logout', { method: 'POST' }).catch(() => {})
    me.value = null
    items.value = []
    await navigateTo('/area/entrar')
  }

  const count = computed(() => items.value.length)
  const estimated = computed(() => items.value.reduce((s, i) => s + (i.price ? Number(i.price) * i.quantity : 0), 0))
  const unpriced = computed(() => items.value.filter(i => !i.price).length)
  const store = computed(() => {
    const stores = me.value?.stores ?? []
    return stores.find(s => s.id === storeId.value) ?? stores[0] ?? null
  })
  function quantityOf(i: ItemKey) {
    return items.value.find(x => keyOf(x) === keyOf(i))?.quantity ?? 0
  }
  function set(item: Omit<CartItem, 'quantity'>, quantity: number) {
    const idx = items.value.findIndex(x => keyOf(x) === keyOf(item))
    if (quantity <= 0) {
      if (idx >= 0) items.value.splice(idx, 1)
    }
    else if (idx >= 0) {
      items.value[idx]!.quantity = quantity
    }
    else {
      items.value.push({ ...item, quantity })
    }
    persist()
  }
  function setStore(id: number | null) {
    storeId.value = id
    persist()
  }
  function clear() {
    items.value = []
    persist()
  }
  return { me, loaded, load, login, logout, items, count, estimated, unpriced, store, quantityOf, set, setStore, clear }
}

// Rótulos da área do cliente.
export const areaCategory: Record<string, string> = { fruit: 'Fruta', vegetable: 'Legume', leafy: 'Verdura', egg: 'Ovos', other: 'Outros' }
export const areaCategoryPlural: Record<string, string> = { fruit: 'Frutas', vegetable: 'Legumes', leafy: 'Verduras', egg: 'Ovos', other: 'Outros' }
export const quoteStatus: Record<string, { label: string, color: 'warning' | 'success' | 'error' | 'neutral' }> = {
  pending: { label: 'Aguardando o comercial', color: 'warning' },
  accepted: { label: 'Virou pedido', color: 'success' },
  rejected: { label: 'Não confirmada', color: 'error' },
  cancelled: { label: 'Cancelada', color: 'neutral' },
}
export const purchaseStatus: Record<string, { label: string, color: 'info' | 'warning' | 'success' | 'neutral' }> = {
  confirmed: { label: 'Confirmado', color: 'info' },
  separated: { label: 'Separado', color: 'warning' },
  delivered: { label: 'Entregue', color: 'success' },
  cancelled: { label: 'Cancelado', color: 'neutral' },
}
export const installmentState: Record<string, string> = { open: 'A vencer', overdue: 'Vencida', paid: 'Paga', cancelled: 'Cancelada' }
export const paymentMethod: Record<string, string> = {
  cash: 'Dinheiro', pix: 'Pix', card: 'Cartão', boleto: 'Boleto', check: 'Cheque', credit: 'A prazo (fiado)',
}
export const money = (v: string | number) => Number(v).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })
// Datas sempre no horário de Brasília (o da empresa), qualquer que seja o do aparelho.
const TZ = 'America/Sao_Paulo'
export const dateBR = (s: string) => s.length === 10 ? s.split('-').reverse().join('/') : new Date(s).toLocaleDateString('pt-BR', { timeZone: TZ })
export const dateTimeBR = (s: string) => new Date(s).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short', timeZone: TZ })
export const unitText = (f: { unitKind: string, unitLabel: string }) => f.unitKind === 'kg' ? 'kg' : f.unitLabel
