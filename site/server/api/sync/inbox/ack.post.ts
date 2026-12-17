// O box avisa o que já entrou nele.
export default defineEventHandler(async (event) => {
  requireBox(event)
  const body = await readBody<{ quotes?: { id: string, boxOrderId: number }[], cancels?: string[], resets?: string[], leads?: string[], signups?: string[] }>(event)
  for (const a of body?.quotes ?? []) {
    const q = await getQuote(String(a.id))
    if (q) await saveQuote({ ...q, acked: true, boxOrderId: Number(a.boxOrderId) || q.boxOrderId })
  }
  for (const id of body?.cancels ?? []) {
    const q = await getQuote(String(id))
    if (q) await saveQuote({ ...q, cancelSent: true })
  }
  for (const id of body?.resets ?? []) {
    if (/^[\w-]{1,64}$/.test(String(id))) await useStorage('data').removeItem(`area:resets:${id}`)
  }
  for (const id of body?.leads ?? []) await removeLead(String(id))
  for (const id of body?.signups ?? []) await removeSignup(String(id))
  setResponseStatus(event, 204)
  return null
})
