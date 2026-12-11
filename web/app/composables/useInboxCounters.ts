import type { InboxMailStatus } from '~/types'

// Caixa de entrada de pedidos: quantos chegaram e ninguém pegou (selo no
// menu), quantos estão comigo, e a situação da leitura do pedidos@.
// Atualiza sozinho quando chega pedido ou alguém mexe (tempo real).
export function useInboxCounters() {
  const auth = useAuthStore()
  const state = useState('inbox-counters', () => ({ new: 0, mine: 0, mail: null as InboxMailStatus | null }))
  const api = useApi()
  async function load() {
    if (!auth.can('sales.view')) return
    const { data } = await api.GET('/inbox/counters')
    if (data) state.value = { new: data.new, mine: data.mine, mail: data.mail }
  }
  onMounted(load)
  useLiveRefresh('inbox', load)
  return { counters: state, reload: load }
}
