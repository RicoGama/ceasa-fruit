// O catálogo que o box envia. Guardado no disco da VPS (storage "data").

export interface CatalogItem {
  id: number
  name: string
  category: 'fruit' | 'exotic' | 'egg'
  description: string | null
  selectOption: boolean
  line: 'faisaozinho' | 'select' | null
}

export interface Catalog {
  hash: string
  generatedAt: string
  receivedAt?: string
  items: CatalogItem[]
}

const KEY = 'catalog.json'

export async function readCatalog(): Promise<Catalog | null> {
  return (await useStorage('data').getItem<Catalog>(KEY)) ?? null
}

export async function writeCatalog(c: Catalog) {
  await useStorage('data').setItem(KEY, { ...c, receivedAt: new Date().toISOString() })
}

const categories = new Set(['fruit', 'exotic', 'egg'])
const lines = new Set(['faisaozinho', 'select', null])

// Confere o formato antes de gravar: um envio quebrado não pode apagar o
// catálogo que está no ar.
export function validCatalog(v: unknown): v is Catalog {
  const c = v as Catalog
  return !!c && typeof c.hash === 'string' && Array.isArray(c.items) && c.items.length <= 2000 && c.items.every(i =>
    typeof i?.id === 'number' && typeof i.name === 'string' && i.name.length > 0 && i.name.length <= 80
    && categories.has(i.category) && (i.description === null || (typeof i.description === 'string' && i.description.length <= 300))
    && typeof i.selectOption === 'boolean' && lines.has(i.line ?? null))
}
