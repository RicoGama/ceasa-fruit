// O box envia os dados de um cliente: preços do dia, lojas, pedidos e o que falta pagar.
export default defineEventHandler(async (event) => {
  requireBox(event)
  const id = Number(getRouterParam(event, 'id'))
  const body = await readBody<CustomerData>(event)
  if (!Number.isInteger(id) || body?.id !== id || !Array.isArray(body.products) || !Array.isArray(body.purchases) || !Array.isArray(body.stores)) {
    throw createError({ statusCode: 422, statusMessage: 'invalid customer' })
  }
  await setCustomer(body)
  setResponseStatus(event, 204)
  return null
})
