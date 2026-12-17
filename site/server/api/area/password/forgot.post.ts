import { randomUUID } from 'node:crypto'

// "Esqueci a senha": fica guardado para o box buscar e mandar o e-mail com o
// link (o e-mail sai do box). Responde sempre igual: não diz se o e-mail existe.
export default defineEventHandler(async (event) => {
  const b = await readBody<{ email?: string }>(event)
  const email = String(b?.email ?? '').trim().toLowerCase().slice(0, 254)
  const ip = getRequestIP(event, { xForwardedFor: true }) ?? '?'
  if (email.includes('@') && !tooManyFailures(`f:${ip}`)) {
    addFailure(`f:${ip}`) // até 8 pedidos por 15 minutos por endereço
    const id = randomUUID()
    await useStorage('data').setItem(`area:resets:${id}`, { id, email, at: new Date().toISOString() })
  }
  setResponseStatus(event, 202)
  return null
})
