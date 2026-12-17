import { defineStore } from 'pinia'

// Carrinho do pedido na área do cliente. Fica guardado no aparelho (por
// conta), para não perder se a pessoa fechar o navegador no meio.
export interface CartItem {
  productId: number
  productName: string
  line?: 'conventional' | 'select' // Faisão Select (vazio = convencional, carrinhos antigos)
  unitKind: 'stock' | 'kg' | 'packaging'
  packagingId: number | null
  unitLabel: string
  price: string | null // o preço visto agora; null = a confirmar
  quantity: number
}

type ItemKey = Pick<CartItem, 'productId' | 'unitKind' | 'packagingId' | 'line'>
const keyOf = (i: ItemKey) => `${i.line ?? 'conventional'}/${i.productId}/${i.unitKind}/${i.packagingId ?? 0}`

export const usePortalCartStore = defineStore('portalCart', () => {
  const items = ref<CartItem[]>([])
  const portal = usePortalStore()
  const storageKey = computed(() => portal.me ? `ceasa-portal-cart-${portal.me.account.id}` : '')

  function restore() {
    if (!import.meta.client || !storageKey.value) return
    try {
      items.value = JSON.parse(localStorage.getItem(storageKey.value) ?? '[]')
    }
    catch {
      items.value = []
    }
  }
  watch(storageKey, restore, { immediate: true })
  watch(items, (v) => {
    if (!import.meta.client || !storageKey.value) return
    try {
      localStorage.setItem(storageKey.value, JSON.stringify(v))
    }
    catch { /* aparelho sem espaço ou modo privado: segue sem guardar */ }
  }, { deep: true })

  const count = computed(() => items.value.length)
  const estimated = computed(() => items.value.reduce((s, i) => s + (i.price ? Number(i.price) * i.quantity : 0), 0))
  const unpriced = computed(() => items.value.filter(i => !i.price).length)

  function quantityOf(i: ItemKey) {
    return items.value.find(x => keyOf(x) === keyOf(i))?.quantity ?? 0
  }
  function set(item: Omit<CartItem, 'quantity'>, quantity: number) {
    const idx = items.value.findIndex(x => keyOf(x) === keyOf(item))
    if (quantity <= 0) {
      if (idx >= 0) items.value.splice(idx, 1)
      return
    }
    if (idx >= 0) items.value[idx]!.quantity = quantity
    else items.value.push({ ...item, quantity })
  }
  function clear() {
    items.value = []
  }

  // Loja compradora (rede com várias lojas): para qual loja vai a cotação.
  // Guardada no aparelho, como os itens.
  const storeId = ref<number | null>(null)
  const storeKey = computed(() => storageKey.value ? `${storageKey.value}-store` : '')
  watch(storeKey, (k) => {
    if (!import.meta.client || !k) return
    try {
      storeId.value = Number(localStorage.getItem(k)) || null
    }
    catch { storeId.value = null }
  }, { immediate: true })
  watch(storeId, (v) => {
    if (!import.meta.client || !storeKey.value) return
    try {
      if (v) localStorage.setItem(storeKey.value, String(v))
      else localStorage.removeItem(storeKey.value)
    }
    catch { /* sem armazenamento: vale só nesta aba */ }
  })
  // Só vale uma loja que ainda é do cliente; com lojas e nenhuma escolhida, a primeira.
  const store = computed(() => {
    const stores = portal.me?.stores ?? []
    return stores.find(s => s.id === storeId.value) ?? stores[0] ?? null
  })
  return { items, count, estimated, unpriced, quantityOf, set, clear, storeId, store }
})
