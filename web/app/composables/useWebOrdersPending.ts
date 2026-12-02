// Quantos pedidos do site estão aguardando o box (selo no menu). Atualiza
// sozinho quando um cliente manda pedido ou alguém decide (tempo real).
export function useWebOrdersPending() {
  const auth = useAuthStore()
  const pending = useState<number>('web-orders-pending', () => 0)
  const api = useApi()
  async function load() {
    if (!auth.can('sales.view')) return
    const { data } = await api.GET('/web-orders', { params: { query: { status: 'pending' } } })
    pending.value = data?.pending ?? 0
  }
  onMounted(load)
  useLiveRefresh('web_orders', load)
  return pending
}
