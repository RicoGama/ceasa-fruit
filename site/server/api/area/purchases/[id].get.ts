export default defineEventHandler(async (event) => {
  const { customer } = await requireMe(event)
  const id = Number(getRouterParam(event, 'id'))
  const p = customer?.purchases.find(x => x.id === id)
  if (!p) throw createError({ statusCode: 404, statusMessage: 'Pedido não encontrado' })
  return p
})
