// Cancelar a cotação enquanto o comercial não respondeu.
export default defineEventHandler(async (event) => {
  const { account } = await requireMe(event)
  const q = await getQuote(String(getRouterParam(event, 'id')))
  if (!q || q.customerId !== account.customerId) throw createError({ statusCode: 404, statusMessage: 'Cotação não encontrada' })
  if (q.status !== 'pending') throw createError({ statusCode: 409, statusMessage: 'O comercial já respondeu esta cotação.' })
  const next = { ...q, status: 'cancelled' as const }
  await saveQuote(next)
  return quoteSummary(next)
})
