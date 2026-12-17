export default defineEventHandler(async (event) => {
  const { account, customer } = await requireMe(event)
  const q = await getQuote(String(getRouterParam(event, 'id')))
  if (!q || q.customerId !== account.customerId) throw createError({ statusCode: 404, statusMessage: 'Cotação não encontrada' })
  return { ...quoteSummary(q), items: q.items, notes: q.notes, cashOnly: q.status === 'pending' && !!customer?.cashOnly }
})
