// Meus dados (só leitura: a alteração é com o comercial).
export default defineEventHandler(async (event) => {
  const { account, customer } = await requireMe(event)
  if (!customer) throw createError({ statusCode: 503, statusMessage: 'Dados ainda não chegaram do sistema.' })
  const { products: _p, purchases: _c, ...rest } = customer
  return { account: { name: account.name, email: account.email }, customer: rest }
})
