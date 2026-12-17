// Quantos pedidos de acesso do site esperam moderação (selo no menu).
// Atualiza sozinho quando chega um pedido ou alguém decide (tempo real).
export function usePortalSignupsPending() {
  const auth = useAuthStore()
  const pending = useState<number>('portal-signups-pending', () => 0)
  const api = useApi()
  async function load() {
    if (!auth.can('customers.view')) return
    const { data } = await api.GET('/portal-signups', { params: { query: { status: 'pending' } } })
    pending.value = data?.pending ?? 0
  }
  onMounted(load)
  useLiveRefresh('customers', load)
  return { pending, load }
}
