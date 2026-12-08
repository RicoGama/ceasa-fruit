// Um item do catálogo, como o box envia para o site (api/internal/site).
// id = o id do produto no sistema do box.
export interface CatalogItem {
  id: number
  name: string
  category: 'fruit' | 'exotic' | 'egg'
  description: string | null
  selectOption: boolean
  line: 'faisaozinho' | 'select' | null
  // Faisão Select hoje: tem caixa Select livre ou esgotou (null = o item não
  // é cotado na linha Select). Catálogos antigos não têm o campo.
  selectStatus?: 'available' | 'sold_out' | null
}

export const categoryLabel = { fruit: 'Frutas', exotic: 'Frutas exóticas', egg: 'Ovos' } as const
