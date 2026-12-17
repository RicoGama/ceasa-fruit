// Pedidos de acesso à área do cliente de quem ainda não tem login. Ficam aqui
// até o box buscar (GET /api/sync/inbox, campo signups) e confirmar (ack).
// Nada é liberado aqui: o comercial modera no sistema, porque pode ser um
// concorrente querendo ver os preços. O site também não diz se o CPF/CNPJ
// já é cliente (isso entregaria quem compra da empresa).
export interface Signup {
  id: string
  personType: 'individual' | 'company'
  document: string
  legalName: string
  tradeName: string
  contactName: string
  email: string
  phone: string
  city: string
  businessType: string
  message: string
  createdAt: string
}

const PREFIX = 'signups'

let lock: Promise<unknown> = Promise.resolve()
export function nextSignupId(): Promise<string> {
  const run = lock.then(async () => {
    const s = useStorage('data')
    const n = (Number(await s.getItem('signups-seq')) || 0) + 1
    await s.setItem('signups-seq', n)
    return String(n)
  })
  lock = run.catch(() => {})
  return run
}

export const saveSignup = (x: Signup) => useStorage('data').setItem(`${PREFIX}:${x.id}`, x)

export async function listSignups(): Promise<Signup[]> {
  const s = useStorage('data')
  const out: Signup[] = []
  for (const k of await s.getKeys(PREFIX)) {
    const x = await s.getItem<Signup>(k)
    if (x) out.push(x)
  }
  return out.sort((a, b) => Number(a.id) - Number(b.id))
}

export async function removeSignup(id: string) {
  if (/^\d{1,12}$/.test(id)) await useStorage('data').removeItem(`${PREFIX}:${id}`)
}

// CPF (11) ou CNPJ (14) com os dígitos verificadores certos.
export function validDocument(d: string): boolean {
  if (!/^\d+$/.test(d) || /^(\d)\1+$/.test(d)) return false
  const digit = (base: string, weights: number[]) => {
    const sum = weights.reduce((acc, w, i) => acc + Number(base[i]) * w, 0)
    const r = sum % 11
    return r < 2 ? 0 : 11 - r
  }
  if (d.length === 11) {
    const w1 = [10, 9, 8, 7, 6, 5, 4, 3, 2]
    const d1 = (() => { const s = w1.reduce((a, w, i) => a + Number(d[i]) * w, 0) * 10 % 11; return s === 10 ? 0 : s })()
    const w2 = [11, 10, 9, 8, 7, 6, 5, 4, 3, 2]
    const d2 = (() => { const s = w2.reduce((a, w, i) => a + Number(d[i]) * w, 0) * 10 % 11; return s === 10 ? 0 : s })()
    return d1 === Number(d[9]) && d2 === Number(d[10])
  }
  if (d.length === 14) {
    const d1 = digit(d, [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2])
    const d2 = digit(d, [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2])
    return d1 === Number(d[12]) && d2 === Number(d[13])
  }
  return false
}

// Limite por IP: 3 pedidos por hora.
const sent = new Map<string, number[]>()
export function signupRateLimited(ip: string): boolean {
  const since = Date.now() - 60 * 60_000
  const list = (sent.get(ip) ?? []).filter(t => t > since)
  if (list.length >= 3) {
    sent.set(ip, list)
    return true
  }
  sent.set(ip, [...list, Date.now()])
  return false
}
