import type { StoreOrder, StoreOrderPreview } from '~/types'
import type { GridLine, GridStore } from '~/components/storeorders/MapGrid.vue'

// Conversões entre a grade da tela e a API do mapa de pedido por lojas.
let key = 1
const n = (s: string | null | undefined) => (s == null || s === '' ? null : Number(s))

// A planilha lida (prévia) → grade.
export function gridFromPreview(p: StoreOrderPreview): { stores: GridStore[], lines: GridLine[] } {
  return {
    stores: p.stores.map(s => ({ storeId: s.storeId ?? null, code: s.code, name: s.knownName ?? s.name })),
    lines: p.lines.map(l => ({
      key: key++,
      product: l.productId ? { id: l.productId, displayName: l.productName ?? '' } : null,
      known: l.known,
      stockUnit: l.stockUnit ?? null,
      customerCode: l.customerCode,
      customerDescription: l.description,
      factor: Number(l.factor),
      unitPrice: Number(l.unitPrice),
      quantities: l.quantities.map(q => (Number(q) > 0 ? Number(q) : null)),
    })),
  }
}

// O mapa gravado → grade.
export function gridFromOrder(o: StoreOrder): { stores: GridStore[], lines: GridLine[] } {
  return {
    stores: o.stores.map(s => ({ storeId: s.id, code: s.code, name: s.name, saleId: s.saleId ?? null, saleNumber: s.saleNumber ?? null })),
    lines: o.lines.map(l => ({
      key: key++,
      product: { id: l.productId, displayName: l.productName },
      known: true,
      stockUnit: l.stockUnit,
      customerCode: l.customerCode ?? '',
      customerDescription: l.customerDescription ?? '',
      factor: Number(l.factor),
      unitPrice: Number(l.unitPrice),
      quantities: l.quantities.map(q => (Number(q) > 0 ? Number(q) : null)),
      available: n(l.available),
    })),
  }
}

// Grade → corpo da API. Erro (texto) se faltar algo.
export function gridToBody(stores: GridStore[], lines: GridLine[]) {
  const filled = lines.filter(l => l.quantities.some(q => (q ?? 0) > 0))
  if (!stores.length) return { error: 'O mapa precisa de pelo menos uma loja' }
  if (!filled.length) return { error: 'Nenhum produto com quantidade' }
  const missing = filled.find(l => !l.product)
  if (missing) return { error: `Escolha o nosso produto para "${missing.customerDescription || missing.customerCode || 'linha sem nome'}"` }
  const noPrice = filled.find(l => l.unitPrice == null)
  if (noPrice) return { error: `Informe o preço de ${noPrice.product!.displayName}` }
  return {
    body: {
      stores: stores.map(s => (s.storeId ? { storeId: s.storeId } : { code: s.code, name: s.name })),
      lines: filled.map(l => ({
        productId: l.product!.id,
        customerCode: l.customerCode || undefined,
        customerDescription: l.customerDescription || undefined,
        factor: String(l.factor || 1),
        unitPrice: (l.unitPrice ?? 0).toFixed(2),
        quantities: l.quantities.map(q => String(q ?? 0)),
      })),
    },
  }
}
