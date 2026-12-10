import type { Unit } from '~/types'

// Os boxes da empresa e o "box atual" desta tela: o padrão das vendas, das
// entradas e do estoque. Começa no box de trabalho da pessoa (cadastro do
// usuário) ou no principal; quem trabalha nos dois troca no topo do menu, e a
// escolha fica guardada neste navegador. Com um box só, as telas escondem a
// escolha e tudo funciona como antes.
const STORAGE_KEY = 'ceasa.unit'

export function useUnits() {
  const auth = useAuthStore()
  const api = useApi()
  const all = useState<Unit[]>('units', () => [])
  const chosen = useState<number | null>('unit-chosen', () => null)

  async function load() {
    const { data } = await api.GET('/units')
    all.value = (data?.items ?? []) as Unit[]
    if (chosen.value === null && import.meta.client) {
      try {
        const saved = Number(localStorage.getItem(STORAGE_KEY))
        if (saved) chosen.value = saved
      }
      catch { /* navegador sem armazenamento: fica no padrão */ }
    }
  }

  const units = computed(() => all.value.filter(u => u.active))
  const multi = computed(() => units.value.length > 1)
  const main = computed(() => units.value.find(u => u.isMain) ?? units.value[0] ?? null)
  // O box atual: o escolhido (se ainda existir), senão o de trabalho, senão o principal.
  const current = computed<number | null>(() => {
    const ok = (id?: number | null) => !!id && units.value.some(u => u.id === id)
    if (ok(chosen.value)) return chosen.value
    if (ok(auth.user?.unitId)) return auth.user!.unitId!
    return main.value?.id ?? null
  })
  const currentUnit = computed(() => units.value.find(u => u.id === current.value) ?? null)

  function setCurrent(id: number) {
    chosen.value = id
    try {
      localStorage.setItem(STORAGE_KEY, String(id))
    }
    catch { /* sem armazenamento: vale só nesta aba */ }
  }
  const name = (id?: number | null) => all.value.find(u => u.id === id)?.name ?? ''
  // Itens de um seletor de box (com "Todos os boxes" quando pedido).
  const items = (withAll = false) => [
    ...(withAll ? [{ label: 'Todos os boxes', value: 0 }] : []),
    ...units.value.map(u => ({ label: u.name, value: u.id })),
  ]

  return { all, units, multi, main, current, currentUnit, setCurrent, name, items, load }
}
