import type { CatalogItem } from '~/types/catalog'

// O catálogo enviado pelo box. Com a página aberta, confere de novo ao
// voltar para a aba e a cada 30 s enquanto ela está visível: o que o box
// mudar (tirar do site, renomear, reordenar) aparece sem recarregar.
export function useCatalog() {
  const res = useFetch<{ items: CatalogItem[], updatedAt: string | null }>('/api/catalog', { key: 'catalog' })
  if (import.meta.client) {
    const refresh = () => {
      if (document.visibilityState === 'visible') res.refresh()
    }
    let timer: ReturnType<typeof setInterval> | undefined
    onMounted(() => {
      document.addEventListener('visibilitychange', refresh)
      timer = setInterval(refresh, 30_000)
    })
    onBeforeUnmount(() => {
      document.removeEventListener('visibilitychange', refresh)
      clearInterval(timer)
    })
  }
  return res
}
