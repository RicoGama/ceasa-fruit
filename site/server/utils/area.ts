// Área do cliente na VPS: o que o box envia, as senhas (só aqui), as sessões
// e as cotações que os clientes mandam. Tudo no armazenamento "data" do
// Nitro (disco da VPS, pasta .data/site).
//
// O box nunca é chamado daqui: ele chama a VPS (rotas /api/sync/*, com o
// SITE_TOKEN) para enviar e para buscar.
import { createHash, randomBytes, scrypt as scryptCb, timingSafeEqual } from 'node:crypto'
import { promisify } from 'node:util'
import type { H3Event } from 'h3'

const scrypt = promisify(scryptCb) as (pw: string, salt: Buffer, keylen: number, opts: object) => Promise<Buffer>
const store = () => useStorage('data')

// --- O que vem do box ------------------------------------------------------------------

export interface SyncToken { hash: string, kind: 'invite' | 'reset', expiresAt: string }
export interface SyncAccount { id: number, customerId: number, name: string, email: string, active: boolean, tokens: SyncToken[] }
export interface AreaOffer { unitKind: 'stock' | 'kg' | 'packaging', packagingId: number | null, unitLabel: string, price: string | null }
export interface AreaProduct { id: number, name: string, category: string, available: boolean, prices: AreaOffer[], select?: { available: boolean, prices: AreaOffer[] } }
export interface AreaStore { id: number, code: string, name: string }
export interface AreaPurchase {
  id: number, number: number, status: string, channel: string, deliveryMode: string, deliveryDate: string | null, soldAt: string,
  total: string, itemCount: number, openAmount: string, nextDue: string | null,
  subtotal: string, discount: string, paymentTerm: string | null, deliveredAt: string | null,
  items: { productName: string, unitLabel: string, quantity: string, unitPrice: string, discount: string, total: string }[]
  installments: { number: number, dueDate: string, amount: string, method: string, paidAmount: string, remaining: string, state: string }[]
}
export interface CustomerData {
  id: number, name: string, tradeName: string | null, document: string | null, email: string | null, phone: string | null, whatsapp: string | null
  address: { postalCode: string | null, street: string | null, number: string | null, complement: string | null, district: string | null, city: string | null, state: string | null }
  company: string, stores: AreaStore[], date: string, products: AreaProduct[], purchases: AreaPurchase[]
  openTotal: string, overdueTotal: string, cashOnly: boolean, updatedAt: string, receivedAt?: string
}

// --- Cotações (nascem aqui) --------------------------------------------------------------

export interface AreaQuoteItem {
  productId: number, productName: string, line: 'conventional' | 'select', unitKind: AreaOffer['unitKind'], packagingId: number | null
  unitLabel: string, quantity: string, quotedPrice: string | null
}
export interface AreaQuote {
  id: string, accountId: number, accountName: string, customerId: number, storeId: number, storeName: string | null
  deliveryMode: 'pickup' | 'delivery', desiredDate: string, notes: string | null, items: AreaQuoteItem[]
  status: 'pending' | 'accepted' | 'rejected' | 'cancelled', createdAt: string
  acked: boolean, boxOrderId: number | null, cancelSent: boolean
  saleId: number | null, saleNumber: number | null, rejectReason: string | null, decidedAt: string | null
}

// --- Acesso ao armazenamento ------------------------------------------------------------

export async function getAccounts(): Promise<SyncAccount[]> {
  return (await store().getItem<SyncAccount[]>('area:accounts')) ?? []
}
export async function setAccounts(a: SyncAccount[]) {
  await store().setItem('area:accounts', a)
}
export async function getCustomer(id: number): Promise<CustomerData | null> {
  return (await store().getItem<CustomerData>(`area:customers:${id}`)) ?? null
}
export async function setCustomer(c: CustomerData) {
  await store().setItem(`area:customers:${c.id}`, { ...c, receivedAt: new Date().toISOString() })
}
export async function removeCustomer(id: number) {
  await store().removeItem(`area:customers:${id}`)
}
export async function getQuote(id: string): Promise<AreaQuote | null> {
  if (!/^\d{1,12}$/.test(id)) return null
  return (await store().getItem<AreaQuote>(`area:quotes:${id}`)) ?? null
}
export async function saveQuote(q: AreaQuote) {
  await store().setItem(`area:quotes:${q.id}`, q)
}
export async function listQuotes(filter: (q: AreaQuote) => boolean): Promise<AreaQuote[]> {
  const keys = await store().getKeys('area:quotes')
  const out: AreaQuote[] = []
  for (const k of keys) {
    const q = await store().getItem<AreaQuote>(k)
    if (q && filter(q)) out.push(q)
  }
  return out.sort((a, b) => Number(b.id) - Number(a.id))
}

// Número da cotação: sequência simples (o servidor do site é um processo só).
let seqLock: Promise<unknown> = Promise.resolve()
export function nextQuoteId(): Promise<string> {
  const run = seqLock.then(async () => {
    const n = ((await store().getItem<number>('area:seq')) ?? 0) + 1
    await store().setItem('area:seq', n)
    return String(n)
  })
  seqLock = run.catch(() => {})
  return run
}

// --- Senhas (scrypt; só na VPS) -----------------------------------------------------------

const SCRYPT = { N: 16384, r: 8, p: 1, maxmem: 64 * 1024 * 1024 }
export async function hashPassword(pw: string): Promise<string> {
  const salt = randomBytes(16)
  const key = await scrypt(pw, salt, 64, SCRYPT)
  return `scrypt$${SCRYPT.N}$${SCRYPT.r}$${SCRYPT.p}$${salt.toString('base64')}$${key.toString('base64')}`
}
export async function checkPassword(pw: string, stored: string): Promise<boolean> {
  const [alg, n, r, p, salt, hash] = stored.split('$')
  if (alg !== 'scrypt' || !salt || !hash) return false
  const want = Buffer.from(hash, 'base64')
  const got = await scrypt(pw, Buffer.from(salt, 'base64'), want.length, { N: Number(n), r: Number(r), p: Number(p), maxmem: SCRYPT.maxmem })
  return got.length === want.length && timingSafeEqual(got, want)
}
export async function getPassword(accountId: number): Promise<string | null> {
  return (await store().getItem<{ hash: string }>(`area:pw:${accountId}`))?.hash ?? null
}
export async function setPassword(accountId: number, pw: string) {
  await store().setItem(`area:pw:${accountId}`, { hash: await hashPassword(pw), setAt: new Date().toISOString() })
}

export const sha256 = (s: string) => createHash('sha256').update(s).digest('hex')

// Link de criar/trocar a senha: o box manda só o hash; o link vale uma vez.
export async function consumeToken(token: string): Promise<SyncAccount | null> {
  const hash = sha256(token.trim())
  if (await store().hasItem(`area:used:${hash}`)) return null
  const now = Date.now()
  const acc = (await getAccounts()).find(a => a.active && a.tokens.some(t => t.hash === hash && Date.parse(t.expiresAt) > now))
  if (!acc) return null
  await store().setItem(`area:used:${hash}`, new Date().toISOString())
  // Os outros links da conta também deixam de valer.
  for (const t of acc.tokens) await store().setItem(`area:used:${t.hash}`, new Date().toISOString())
  return acc
}

// --- Sessões ---------------------------------------------------------------------------------

export const COOKIE = 'faisao_area'
const SESSION_DAYS = 30
interface Session { accountId: number, createdAt: string, expiresAt: string }

export async function createSession(event: H3Event, accountId: number) {
  const token = randomBytes(32).toString('base64url')
  const expires = new Date(Date.now() + SESSION_DAYS * 864e5)
  await store().setItem(`area:sessions:${sha256(token)}`, { accountId, createdAt: new Date().toISOString(), expiresAt: expires.toISOString() } satisfies Session)
  setCookie(event, COOKIE, token, {
    httpOnly: true, sameSite: 'lax', path: '/', expires,
    secure: getRequestProtocol(event, { xForwardedProto: true }) === 'https',
  })
}
export async function endSession(event: H3Event) {
  const token = getCookie(event, COOKIE)
  if (token) await store().removeItem(`area:sessions:${sha256(token)}`)
  deleteCookie(event, COOKIE, { path: '/' })
}
// Encerra todas as sessões de uma conta (senha trocada).
export async function endAccountSessions(accountId: number) {
  for (const k of await store().getKeys('area:sessions')) {
    const s = await store().getItem<Session>(k)
    if (s?.accountId === accountId) await store().removeItem(k)
  }
}

export interface AreaMe { account: SyncAccount, customer: CustomerData | null }

// requireMe: a conta logada (ativa) e os dados do cliente dela; senão, 401.
export async function requireMe(event: H3Event): Promise<AreaMe> {
  const token = getCookie(event, COOKIE)
  if (token) {
    const key = `area:sessions:${sha256(token)}`
    const s = await store().getItem<Session>(key)
    if (s && Date.parse(s.expiresAt) > Date.now()) {
      const account = (await getAccounts()).find(a => a.id === s.accountId && a.active)
      if (account) return { account, customer: await getCustomer(account.customerId) }
    }
    if (s) await store().removeItem(key)
  }
  throw createError({ statusCode: 401, statusMessage: 'not signed in' })
}

// --- Segredo do box --------------------------------------------------------------------------

export function requireBox(event: H3Event) {
  const token = useRuntimeConfig(event).siteToken
  const got = (getHeader(event, 'authorization') ?? '').replace(/^Bearer /, '')
  if (!token || got.length !== token.length || !timingSafeEqual(Buffer.from(got), Buffer.from(token))) {
    throw createError({ statusCode: 401, statusMessage: 'invalid token' })
  }
}

// --- Limite de tentativas de entrar ---------------------------------------------------------

const failures = new Map<string, number[]>()
export function tooManyFailures(key: string): boolean {
  const since = Date.now() - 15 * 60_000
  const list = (failures.get(key) ?? []).filter(t => t > since)
  failures.set(key, list)
  return list.length >= 8
}
export function addFailure(key: string) {
  failures.set(key, [...(failures.get(key) ?? []), Date.now()])
}

// Hoje no Rio (a data das cotações).
export function todayRio(): string {
  return new Intl.DateTimeFormat('sv-SE', { timeZone: 'America/Sao_Paulo' }).format(new Date())
}

// --- Respostas ------------------------------------------------------------------------------

// O que as telas recebem de quem está logado.
export function meBody(account: SyncAccount, customer: CustomerData | null) {
  return {
    account: { id: account.id, name: account.name, email: account.email },
    customer: { id: account.customerId, name: customer?.name ?? '', tradeName: customer?.tradeName ?? null },
    company: customer?.company ?? 'Irmãos Faisão',
    stores: customer?.stores ?? [],
    cashOnly: !!customer?.cashOnly,
    // Quando chegou a última atualização do box (se o box ficar sem
    // internet, a tela mostra "atualizado às ...").
    updatedAt: customer?.updatedAt ?? null,
  }
}

export function quoteSummary(q: AreaQuote) {
  const priced = q.items.filter(i => i.quotedPrice)
  return {
    id: q.id, status: q.status, deliveryMode: q.deliveryMode, desiredDate: q.desiredDate, createdAt: q.createdAt,
    storeName: q.storeName, accountName: q.accountName, itemCount: q.items.length, unpricedCount: q.items.length - priced.length,
    estimatedTotal: priced.reduce((s, i) => s + Number(i.quotedPrice) * Number(i.quantity), 0).toFixed(2),
    saleId: q.saleId, saleNumber: q.saleNumber, rejectReason: q.rejectReason, decidedAt: q.decidedAt,
    // Entrou no sistema? (sem internet no box, fica esperando aqui)
    received: q.acked,
  }
}
