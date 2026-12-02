// Área do cliente (/portal/**): sessão própria, separada da dos funcionários.
//   /portal/entrar, /portal/esqueci-senha, /portal/criar-senha -> sem login
//   o resto de /portal                                          -> cliente logado
export default defineNuxtRouteMiddleware(async (to) => {
  if (to.path !== '/portal' && !to.path.startsWith('/portal/')) return
  const guest = ['/portal/entrar', '/portal/esqueci-senha', '/portal/criar-senha'].includes(to.path)
  const portal = usePortalStore()
  if (!portal.loaded) await portal.fetchMe()
  if (guest) {
    // Criar senha vale mesmo logado (o link do e-mail pode ser de outra pessoa).
    if (portal.isLoggedIn && to.path === '/portal/entrar') return navigateTo('/portal')
    return
  }
  if (!portal.isLoggedIn) return navigateTo({ path: '/portal/entrar', query: to.fullPath !== '/portal' ? { redirect: to.fullPath } : {} })
})
