// O catálogo para as páginas do site (só o que é público).
// Sem guardar no navegador: o box envia na hora quando algo muda, então a
// página precisa perguntar sempre. A ETag (o hash do catálogo) deixa a
// resposta "não mudou" (304) sem corpo, para não pesar.
export default defineEventHandler(async (event) => {
  const c = await readCatalog()
  const etag = `"${c?.hash ?? 'vazio'}"`
  setResponseHeader(event, 'Cache-Control', 'no-cache')
  setResponseHeader(event, 'ETag', etag)
  if (getRequestHeader(event, 'if-none-match') === etag) {
    setResponseStatus(event, 304)
    return null
  }
  return { items: c?.items ?? [], updatedAt: c?.generatedAt ?? null }
})
