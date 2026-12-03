// O catálogo para as páginas do site (só o que é público).
export default defineEventHandler(async (event) => {
  const c = await readCatalog()
  setResponseHeader(event, 'Cache-Control', 'public, max-age=60')
  return { items: c?.items ?? [], updatedAt: c?.generatedAt ?? null }
})
