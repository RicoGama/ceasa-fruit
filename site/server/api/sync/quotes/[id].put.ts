// A resposta do box para uma cotação: virou o pedido nº X, ou recusada (com o motivo).
export default defineEventHandler(async (event) => {
  requireBox(event)
  const q = await getQuote(String(getRouterParam(event, 'id')))
  if (!q) throw createError({ statusCode: 404, statusMessage: 'quote not found' })
  const b = await readBody<{ status: AreaQuote['status'], boxOrderId?: number, saleId?: number | null, saleNumber?: number | null, rejectReason?: string | null, decidedAt?: string | null }>(event)
  if (!['pending', 'accepted', 'rejected', 'cancelled'].includes(b?.status)) {
    throw createError({ statusCode: 422, statusMessage: 'invalid status' })
  }
  await saveQuote({
    ...q, status: b.status, acked: true, boxOrderId: b.boxOrderId ?? q.boxOrderId,
    saleId: b.saleId ?? null, saleNumber: b.saleNumber ?? null, rejectReason: b.rejectReason ?? null, decidedAt: b.decidedAt ?? null,
    cancelSent: b.status === 'cancelled' ? true : q.cancelSent,
  })
  setResponseStatus(event, 204)
  return null
})
