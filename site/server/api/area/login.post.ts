// Entrar na área do cliente (e-mail e senha; a senha só existe na VPS).
export default defineEventHandler(async (event) => {
  const b = await readBody<{ email?: string, password?: string }>(event)
  const email = String(b?.email ?? '').trim().toLowerCase().slice(0, 254)
  const password = String(b?.password ?? '').slice(0, 128)
  const ip = getRequestIP(event, { xForwardedFor: true }) ?? '?'
  if (tooManyFailures(`e:${email}`) || tooManyFailures(`i:${ip}`)) {
    throw createError({ statusCode: 429, statusMessage: 'Muitas tentativas. Espere 15 minutos e tente de novo.' })
  }
  const account = (await getAccounts()).find(a => a.email === email && a.active)
  const stored = account ? await getPassword(account.id) : null
  // Sem conta, compara mesmo assim (o tempo da resposta não entrega se o e-mail existe).
  const ok = await checkPassword(password, stored ?? 'scrypt$16384$8$1$AAAAAAAAAAAAAAAAAAAAAA==$AAAA')
  if (!account || !stored || !ok) {
    addFailure(`e:${email}`)
    addFailure(`i:${ip}`)
    throw createError({ statusCode: 401, statusMessage: 'E-mail ou senha não conferem.' })
  }
  await createSession(event, account.id)
  return meBody(account, await getCustomer(account.customerId))
})
