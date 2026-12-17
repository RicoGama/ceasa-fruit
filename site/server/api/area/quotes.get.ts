// Minhas cotações.
export default defineEventHandler(async (event) => {
  const { account } = await requireMe(event)
  const list = await listQuotes(q => q.customerId === account.customerId)
  return { items: list.map(quoteSummary) }
})
