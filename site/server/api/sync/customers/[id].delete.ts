// Cliente sem conta ativa: os dados dele saem da VPS.
export default defineEventHandler(async (event) => {
  requireBox(event)
  const id = Number(getRouterParam(event, 'id'))
  if (!Number.isInteger(id)) throw createError({ statusCode: 422, statusMessage: 'invalid id' })
  await removeCustomer(id)
  setResponseStatus(event, 204)
  return null
})
