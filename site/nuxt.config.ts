import { guideLink, guides } from './app/utils/guides'

// Site institucional da Irmãos Faisão. Roda numa VPS na internet, separado
// do sistema (que fica no servidor do box). O box envia o catálogo para cá
// (PUT /api/catalog, com o token combinado) e o site mostra a última lista
// recebida: se a internet do box cair, o site continua no ar. A área do
// cliente (/area) também mora aqui, com login próprio: o box envia as contas,
// os preços de cada cliente e os pedidos, e busca as cotações (/api/sync/*).
export default defineNuxtConfig({
  modules: ['@nuxt/ui'],
  css: ['~/assets/css/main.css'],
  ui: { fonts: false },
  icon: {
    clientBundle: { scan: { globInclude: ['**/*.{vue,ts}'] } },
    provider: 'server',
    fallbackToApi: false,
  },
  colorMode: { preference: 'light', fallback: 'light' },
  devtools: { enabled: false },
  app: {
    head: {
      htmlAttrs: { lang: 'pt-BR' },
      link: [{ rel: 'icon', type: 'image/png', href: '/favicon.png' }],
    },
  },
  runtimeConfig: {
    // Segredo combinado com o box (o mesmo SITE_TOKEN da API). NUXT_SITE_TOKEN.
    siteToken: '',
  },
  // Onde a VPS guarda o catálogo recebido (sobrevive a reinícios).
  nitro: {
    storage: { data: { driver: 'fs', base: './.data/site' } },
    // Guias com texto: páginas prontas no build (a lista vem de utils/guides.ts).
    prerender: { routes: guides.map(guideLink).filter((r): r is string => !!r) },
  },
  routeRules: {
    '/': { prerender: true },
    '/empresa': { prerender: true },
    '/supermercados': { prerender: true },
    '/conteudos': { prerender: true },
    // Área do cliente: só no navegador (os dados vêm da sessão), fora dos buscadores.
    '/area/**': { ssr: false, headers: { 'X-Robots-Tag': 'noindex, nofollow' } },
    '/area': { ssr: false, headers: { 'X-Robots-Tag': 'noindex, nofollow' } },
    '/api/area/**': { headers: { 'Cache-Control': 'no-store' } },
  },
  // Desenvolvimento: aceita o endereço local ceasa-fruit.test (só vale no
  // "npm run dev"; em produção o Vite não roda).
  vite: {
    server: { allowedHosts: ['ceasa-fruit.test'] },
  },
  compatibilityDate: '2025-07-15',
})
