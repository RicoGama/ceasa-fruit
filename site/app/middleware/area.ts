// Páginas da área do cliente: sem sessão, vai para a entrada (e volta depois).
export default defineNuxtRouteMiddleware(async (to) => {
  const area = useArea()
  if (!area.loaded.value || !area.me.value) await area.load()
  if (!area.me.value) return navigateTo({ path: '/area/entrar', query: { volta: to.fullPath } })
})
