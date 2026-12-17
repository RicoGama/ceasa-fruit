// Criar a senha (convite) ou trocar (esqueci a senha), com o link do e-mail.
// O link vale uma vez; as sessões abertas da conta são encerradas.
export default defineEventHandler(async (event) => {
  const b = await readBody<{ token?: string, password?: string }>(event)
  const password = String(b?.password ?? '')
  if (password.length < 8 || password.length > 128) {
    throw createError({ statusCode: 422, statusMessage: 'A senha precisa ter de 8 a 128 caracteres.' })
  }
  const account = await consumeToken(String(b?.token ?? ''))
  if (!account) throw createError({ statusCode: 400, statusMessage: 'Link inválido ou vencido. Peça um novo.' })
  await setPassword(account.id, password)
  await endAccountSessions(account.id)
  setResponseStatus(event, 204)
  return null
})
