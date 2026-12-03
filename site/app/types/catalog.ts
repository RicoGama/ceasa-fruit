// Um item do catálogo, como o box envia para o site (api/internal/site).
// id = o id do produto no sistema do box.
export interface CatalogItem {
  id: number
  name: string
  category: 'fruit' | 'exotic' | 'egg'
  description: string | null
  selectOption: boolean
  line: 'faisaozinho' | 'select' | null
}

export const categoryLabel = { fruit: 'Frutas', exotic: 'Frutas exóticas', egg: 'Ovos' } as const
