// O que espera o box: cotações novas, cancelamentos de cotações que o box já
// recebeu, pedidos de "esqueci a senha" (o e-mail sai do box) e as
// solicitações do formulário público "Minha cotação".
export default defineEventHandler(async (event) => {
  requireBox(event)
  const quotes = await listQuotes(q => q.status === 'pending' && !q.acked)
  const cancels = await listQuotes(q => q.status === 'cancelled' && q.acked && !q.cancelSent)
  const resets: { id: string, email: string }[] = []
  for (const k of await useStorage('data').getKeys('area:resets')) {
    const r = await useStorage('data').getItem<{ id: string, email: string }>(k)
    if (r) resets.push(r)
  }
  return {
    quotes: quotes.reverse().map(q => ({
      id: q.id, accountId: q.accountId, customerId: q.customerId, storeId: q.storeId, deliveryMode: q.deliveryMode,
      desiredDate: q.desiredDate, notes: q.notes,
      items: q.items.map(i => ({ productId: i.productId, line: i.line, unitKind: i.unitKind, packagingId: i.packagingId, quantity: i.quantity })),
    })),
    cancels: cancels.map(q => q.id),
    resets,
    leads: (await listLeads()).slice(0, 200),
    signups: (await listSignups()).slice(0, 200),
  }
})
