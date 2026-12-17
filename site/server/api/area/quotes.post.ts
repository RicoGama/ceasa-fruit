// Enviar a cotação. Fica guardada aqui até o box buscar (a cada poucos
// segundos; se o box estiver sem internet, espera). Cada item precisa ser uma
// forma de comprar do catálogo do cliente; o preço é o que ele vê agora
// (o box confere de novo ao receber).
interface Body {
  deliveryMode?: string, desiredDate?: string, notes?: string, storeId?: number
  items?: { productId: number, line?: string, unitKind: string, packagingId?: number | null, quantity: string }[]
}

export default defineEventHandler(async (event) => {
  const { account, customer } = await requireMe(event)
  if (!customer) throw createError({ statusCode: 503, statusMessage: 'O catálogo ainda não chegou do sistema. Tente em instantes.' })
  const b = await readBody<Body>(event)
  const today = todayRio()
  const desired = String(b?.desiredDate || today)
  if (!/^\d{4}-\d{2}-\d{2}$/.test(desired) || desired < today) throw createError({ statusCode: 422, statusMessage: 'A data não pode ser no passado.' })
  const mode = b?.deliveryMode === 'delivery' ? 'delivery' : 'pickup'
  const notes = String(b?.notes ?? '').trim().slice(0, 500) || null
  let store: AreaStore | null = null
  if (b?.storeId) {
    store = customer.stores.find(s => s.id === Number(b.storeId)) ?? null
    if (!store) throw createError({ statusCode: 422, statusMessage: 'Loja não encontrada.' })
  }
  const raw = Array.isArray(b?.items) ? b.items : []
  if (!raw.length || raw.length > 100) throw createError({ statusCode: 422, statusMessage: 'A cotação precisa ter de 1 a 100 itens.' })
  const items: AreaQuoteItem[] = []
  for (const it of raw) {
    const qty = Number(it?.quantity)
    if (!Number.isFinite(qty) || qty <= 0 || qty > 1e6 || !/^\d+(\.\d{1,3})?$/.test(String(it.quantity))) {
      throw createError({ statusCode: 422, statusMessage: 'Quantidade inválida.' })
    }
    const p = customer.products.find(x => x.id === Number(it.productId))
    const line = it.line === 'select' ? 'select' : 'conventional'
    const offers = line === 'select' ? p?.select?.prices : p?.prices
    const f = offers?.find(o => o.unitKind === it.unitKind && (o.packagingId ?? null) === (it.packagingId ?? null))
    if (!p || !f) throw createError({ statusCode: 422, statusMessage: 'Algum produto não está mais no catálogo. Atualize a página.' })
    items.push({
      productId: p.id, productName: p.name, line, unitKind: f.unitKind, packagingId: f.packagingId ?? null,
      unitLabel: f.unitLabel, quantity: String(it.quantity), quotedPrice: f.price,
    })
  }
  const q: AreaQuote = {
    id: await nextQuoteId(), accountId: account.id, accountName: account.name, customerId: account.customerId,
    storeId: store?.id ?? 0, storeName: store?.name ?? null, deliveryMode: mode, desiredDate: desired, notes, items,
    status: 'pending', createdAt: new Date().toISOString(), acked: false, boxOrderId: null, cancelSent: false,
    saleId: null, saleNumber: null, rejectReason: null, decidedAt: null,
  }
  await saveQuote(q)
  setResponseStatus(event, 201)
  return quoteSummary(q)
})
