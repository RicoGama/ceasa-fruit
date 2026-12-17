// Solicitações de cotação do formulário público ("Minha cotação"), de quem
// não tem login. Ficam guardadas aqui até o box buscar (GET /api/sync/inbox)
// e confirmar que entraram (ack); depois de confirmadas, são apagadas daqui.
export interface LeadItem {
  productId: number
  name: string
  select: boolean
  quantity: number
  unit: string
}

export interface Lead {
  id: string
  company: string
  name: string
  businessType: string
  city: string
  phone: string
  email: string
  frequency: string
  interest: string
  notes: string
  items: LeadItem[]
  createdAt: string
}

const PREFIX = 'leads'

let lock: Promise<unknown> = Promise.resolve()
// Número de protocolo sequencial (o visitante recebe "Solicitação nº 12").
export function nextLeadId(): Promise<string> {
  const run = lock.then(async () => {
    const s = useStorage('data')
    const n = (Number(await s.getItem('leads-seq')) || 0) + 1
    await s.setItem('leads-seq', n)
    return String(n)
  })
  lock = run.catch(() => {})
  return run
}

export const saveLead = (l: Lead) => useStorage('data').setItem(`${PREFIX}:${l.id}`, l)

export async function listLeads(): Promise<Lead[]> {
  const s = useStorage('data')
  const out: Lead[] = []
  for (const k of await s.getKeys(PREFIX)) {
    const l = await s.getItem<Lead>(k)
    if (l) out.push(l)
  }
  return out.sort((a, b) => Number(a.id) - Number(b.id))
}

export async function removeLead(id: string) {
  if (/^\d{1,12}$/.test(id)) await useStorage('data').removeItem(`${PREFIX}:${id}`)
}

// Limite por IP: no máximo 5 solicitações por hora (contra robô).
const sent = new Map<string, number[]>()
export function leadRateLimited(ip: string): boolean {
  const since = Date.now() - 60 * 60_000
  const list = (sent.get(ip) ?? []).filter(t => t > since)
  if (list.length >= 5) {
    sent.set(ip, list)
    return true
  }
  sent.set(ip, [...list, Date.now()])
  return false
}
