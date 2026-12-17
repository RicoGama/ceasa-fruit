// O catálogo com o preço do dia DESTE cliente (o box já aplicou a tabela dele).
export default defineEventHandler(async (event) => {
  const { customer } = await requireMe(event)
  return { date: customer?.date ?? todayRio(), updatedAt: customer?.updatedAt ?? null, items: customer?.products ?? [] }
})
