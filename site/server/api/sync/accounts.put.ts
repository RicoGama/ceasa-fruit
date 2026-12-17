// O box envia todas as contas (sem senha). Conta que sumiu ou ficou inativa
// perde o acesso na hora (requireMe confere a cada pedido).
export default defineEventHandler(async (event) => {
  requireBox(event)
  const body = await readBody<{ accounts: SyncAccount[] }>(event)
  const ok = Array.isArray(body?.accounts) && body.accounts.length <= 10000 && body.accounts.every(a =>
    Number.isInteger(a?.id) && Number.isInteger(a.customerId) && typeof a.name === 'string' && typeof a.email === 'string'
    && typeof a.active === 'boolean' && Array.isArray(a.tokens))
  if (!ok) throw createError({ statusCode: 422, statusMessage: 'invalid accounts' })
  await setAccounts(body.accounts.map(a => ({ ...a, email: a.email.trim().toLowerCase() })))
  setResponseStatus(event, 204)
  return null
})
