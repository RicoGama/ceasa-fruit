// As formas de vender um produto (unidade de estoque, quilo, embalagens),
// para os seletores de "vendido por". Guarda o que já buscou.
export interface ProductUnits {
  stockUnit: keyof typeof stockUnitLabels
  sellsByWeight: boolean
  nominalWeightKg: string | null
  shelfLifeDays: number | null
  selectEligible: boolean // pode ser vendido como Faisão Select
  packagings: { id: number, name: string, quantity: string | null }[]
}

const cache = new Map<number, ProductUnits>()

export function useProductUnits() {
  const api = useApi()

  async function load(id: number): Promise<ProductUnits | null> {
    if (cache.has(id)) return cache.get(id)!
    const { data } = await api.GET('/products/{id}', { params: { path: { id } } })
    if (!data) return null
    const info: ProductUnits = {
      stockUnit: data.stockUnit,
      sellsByWeight: data.sellsByWeight,
      nominalWeightKg: data.nominalWeightKg ?? null,
      shelfLifeDays: data.shelfLifeDays ?? null,
      selectEligible: !!data.selectEligible,
      packagings: (data.packagings ?? []).map(p => ({ id: p.id, name: p.name, quantity: p.quantity ?? null })),
    }
    cache.set(id, info)
    return info
  }

  // Opções do seletor: value 'stock' | 'kg' | 'pk:<id>'.
  function options(info: ProductUnits | null) {
    if (!info) return [{ value: 'stock', label: 'Unidade' }]
    const out: { value: string, label: string }[] = [{ value: 'stock', label: stockUnitLabels[info.stockUnit] }]
    if (info.sellsByWeight && info.stockUnit !== 'kg') out.push({ value: 'kg', label: 'Quilo (kg)' })
    for (const p of info.packagings) out.push({ value: `pk:${p.id}`, label: p.name })
    return out
  }

  return { load, options }
}

// 'pk:12' -> { unitKind: 'packaging', packagingId: 12 }
export function splitUnit(unit: string) {
  return unit.startsWith('pk:')
    ? { unitKind: 'packaging' as const, packagingId: Number(unit.slice(3)) }
    : { unitKind: unit as 'stock' | 'kg', packagingId: undefined }
}
export function joinUnit(unitKind: string, packagingId?: number | null) {
  return unitKind === 'packaging' ? `pk:${packagingId}` : unitKind
}
