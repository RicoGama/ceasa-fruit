// Envio do formulário público "Minha cotação". Guarda aqui; o box busca e a
// solicitação cai na caixa de entrada de pedidos do comercial.
const units = new Set(['box', 'kg', 'unit', 'dozen', 'tray', 'pack'])
const str = (v: unknown, max: number) => String(v ?? '').replace(/\s+/g, ' ').trim().slice(0, max)

export default defineEventHandler(async (event) => {
  const b = await readBody<Record<string, unknown>>(event)
  // Campo escondido: só robô preenche. Responde como se tivesse dado certo.
  if (str(b?.website, 200)) {
    setResponseStatus(event, 201)
    return { id: '0' }
  }
  const ip = getRequestIP(event, { xForwardedFor: true }) ?? 'unknown'
  if (leadRateLimited(ip)) {
    throw createError({ statusCode: 429, statusMessage: 'Muitas solicitações em pouco tempo. Tente de novo mais tarde ou fale com a gente pelo telefone.' })
  }
  const company = str(b?.company, 120)
  const name = str(b?.name, 120)
  const phone = str(b?.phone, 40)
  const email = str(b?.email, 160).toLowerCase()
  const notes = String(b?.notes ?? '').trim().slice(0, 2000)
  if (company.length < 2 || name.length < 2) throw createError({ statusCode: 422, statusMessage: 'Informe a empresa e o seu nome.' })
  if (!phone && !email) throw createError({ statusCode: 422, statusMessage: 'Informe um telefone ou e-mail para o retorno.' })
  if (email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) throw createError({ statusCode: 422, statusMessage: 'E-mail inválido.' })

  const raw = Array.isArray(b?.items) ? (b.items as Record<string, unknown>[]).slice(0, 100) : []
  const items = raw.map(i => ({
    productId: Math.trunc(Number(i?.id)),
    name: str(i?.name, 120),
    select: i?.select === true,
    quantity: Math.min(Math.max(Math.trunc(Number(i?.quantity)) || 1, 1), 99999),
    unit: units.has(String(i?.unit)) ? String(i?.unit) : 'box',
  })).filter(i => Number.isInteger(i.productId) && i.productId > 0 && i.name)
  if (!items.length && notes.length < 3) {
    throw createError({ statusCode: 422, statusMessage: 'Escolha produtos no catálogo ou descreva o seu interesse nas observações.' })
  }

  const lead: Lead = {
    id: await nextLeadId(), company, name, phone, email, notes, items,
    businessType: str(b?.businessType, 60), city: str(b?.city, 80),
    frequency: str(b?.frequency, 60), interest: str(b?.interest, 80),
    createdAt: new Date().toISOString(),
  }
  await saveLead(lead)
  setResponseStatus(event, 201)
  return { id: lead.id }
})
