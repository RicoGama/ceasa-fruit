export default defineEventHandler(async (event) => {
  const { account, customer } = await requireMe(event)
  return meBody(account, customer)
})
