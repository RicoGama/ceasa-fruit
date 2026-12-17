// "Solicite o seu cadastro": guarda o pedido para o box buscar. A resposta é
// sempre a mesma (não diz se o CPF/CNPJ ou o e-mail já existem).
const str = (v: unknown, max: number) => String(v ?? '').replace(/\s+/g, ' ').trim().slice(0, max)

export default defineEventHandler(async (event) => {
  const b = await readBody<Record<string, unknown>>(event)
  if (str(b?.website, 200)) { // campo escondido: só robô preenche
    setResponseStatus(event, 202)
    return null
  }
  const document = String(b?.document ?? '').replace(/\D/g, '')
  const legalName = str(b?.legalName, 150)
  const contactName = str(b?.contactName, 120)
  const email = str(b?.email, 150).toLowerCase()
  const phone = str(b?.phone, 20)
  if (!validDocument(document)) throw createError({ statusCode: 422, statusMessage: 'CPF ou CNPJ inválido.' })
  if (legalName.length < 2) throw createError({ statusCode: 422, statusMessage: 'Informe a razão social ou o nome completo.' })
  if (contactName.length < 2) throw createError({ statusCode: 422, statusMessage: 'Informe o seu nome.' })
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) throw createError({ statusCode: 422, statusMessage: 'E-mail inválido.' })
  if (phone.replace(/\D/g, '').length < 10) throw createError({ statusCode: 422, statusMessage: 'Informe um telefone com DDD.' })

  // Limite por IP (conta só os pedidos válidos: errar a digitação não bloqueia).
  const ip = getRequestIP(event, { xForwardedFor: true }) ?? 'unknown'
  if (signupRateLimited(ip)) {
    throw createError({ statusCode: 429, statusMessage: 'Muitos pedidos em pouco tempo. Tente de novo mais tarde.' })
  }
  // O mesmo CPF/CNPJ esperando: não acumula pedidos repetidos.
  if (!(await listSignups()).some(s => s.document === document && s.email === email)) {
    await saveSignup({
      id: await nextSignupId(),
      personType: document.length === 11 ? 'individual' : 'company',
      document, legalName, contactName, email, phone,
      tradeName: str(b?.tradeName, 150), city: str(b?.city, 80), businessType: str(b?.businessType, 60),
      message: String(b?.message ?? '').trim().slice(0, 1000),
      createdAt: new Date().toISOString(),
    })
  }
  setResponseStatus(event, 202)
  return null
})
