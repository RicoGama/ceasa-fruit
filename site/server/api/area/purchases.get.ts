// Meus pedidos (as vendas dos últimos 90 dias e as que ainda têm o que pagar).
export default defineEventHandler(async (event) => {
  const { customer } = await requireMe(event)
  const status = String(getQuery(event).status ?? '')
  const all = customer?.purchases ?? []
  const items = all.filter(p => !status || p.status === status).map(({ items: _i, installments: _n, ...p }) => p)
  return { items, total: items.length, openTotal: customer?.openTotal ?? '0.00', overdueTotal: customer?.overdueTotal ?? '0.00', updatedAt: customer?.updatedAt ?? null }
})
