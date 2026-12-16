import type { Shortage } from '~/types'

// Pedidos com falta: confirmados que o estoque livre não cobre. A conta é
// feita na hora pela API, então muda sozinha quando chega mercadoria, um
// lote é liberado ou uma venda muda (tempo real de estoque e de vendas).
// pending = os que ninguém decidiu ainda (selo no menu).
export function useShortages() {
  const auth = useAuthStore()
  const state = useState('shortages', () => ({ items: [] as Shortage[], pending: 0, loaded: false }))
  const api = useApi()
  const boxes = useUnits()
  async function load() {
    if (!auth.can('sales.view') && !auth.can('stock.view')) return
    const unitId = boxes.multi.value ? boxes.current.value ?? undefined : undefined
    const { data } = await api.GET('/stock/shortages', { params: { query: { unitId } } })
    if (data) state.value = { items: data.items as Shortage[], pending: data.pending, loaded: true }
  }
  onMounted(load)
  watch(boxes.current, load)
  useLiveRefresh('stock', load)
  useLiveRefresh('sales', load)
  return { state, reload: load }
}
