import { timingSafeEqual } from 'node:crypto'

// O box envia o catálogo (só o box conhece o token). Responde 204.
export default defineEventHandler(async (event) => {
  const token = useRuntimeConfig(event).siteToken
  const got = (getHeader(event, 'authorization') ?? '').replace(/^Bearer /, '')
  if (!token || got.length !== token.length || !timingSafeEqual(Buffer.from(got), Buffer.from(token))) {
    throw createError({ statusCode: 401, statusMessage: 'invalid token' })
  }
  const body = await readBody(event)
  if (!validCatalog(body)) {
    throw createError({ statusCode: 422, statusMessage: 'invalid catalog' })
  }
  await writeCatalog(body)
  setResponseStatus(event, 204)
  return null
})
