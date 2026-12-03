// Configuração do Nuxt. Documentação: https://nuxt.com/docs/api/nuxt-config
export default defineNuxtConfig({
  modules: ['@nuxt/ui', '@pinia/nuxt'],

  css: ['~/assets/css/main.css'],

  ui: {
    // Usamos a fonte do sistema; desliga o @nuxt/fonts (que consultaria
    // catálogos de fontes na internet a cada build/dev).
    fonts: false,
  },

  icon: {
    // Embute no JavaScript do app todos os ícones usados no código (procura
    // "i-lucide-..." nos arquivos). Assim nenhum ícone é baixado em tempo de
    // execução — nem da internet, nem do servidor.
    // A varredura padrão não olha arquivos .ts; incluímos para pegar ícones
    // escritos em composables (ex.: os indicadores do painel).
    clientBundle: { scan: { globInclude: ['**/*.{vue,ts}'] } },
    // Ícones que não estiverem no pacote vêm do próprio Nuxt (nunca da internet).
    // O caminho padrão seria /api/_nuxt_icon, mas /api/** é da API em Go.
    provider: 'server',
    localApiEndpoint: '/_nuxt_icon',
    fallbackToApi: false,
  },

  devtools: { enabled: true },

  app: {
    head: {
      htmlAttrs: { lang: 'pt-BR' },
      title: 'CEASA Fruit',
      link: [
        { rel: 'icon', type: 'image/png', href: '/favicon.png' },
        { rel: 'apple-touch-icon', href: '/apple-touch-icon.png' },
      ],
    },
  },

  // Marca do cliente desta instalação (logo, nome). Pode ser trocada sem
  // rebuild com as variáveis NUXT_PUBLIC_BRAND_NAME e NUXT_PUBLIC_BRAND_LOGO.
  runtimeConfig: {
    // Endereço da API em Go, visto pelo servidor do Nuxt (NUXT_API_URL).
    apiUrl: 'http://localhost:8080',
    public: {
      // Estilo do mapa da frota (MapLibre). OpenFreeMap: gratuito, sem chave.
      // Precisa de internet; sem ela, o mapa fica sem fundo mas os veículos
      // continuam aparecendo. NUXT_PUBLIC_MAP_STYLE_URL troca o provedor.
      mapStyleUrl: 'https://tiles.openfreemap.org/styles/liberty',
      brand: {
        name: 'Irmãos Faisão Frutícola',
        logo: '/brand/logo.webp',
      },
    },
  },

  // Renderização por rota:
  // - site público: HTML gerado no build (rápido e bom para SEO)
  // - login e dashboard: SPA, renderizados só no navegador (não precisam de SEO)
  routeRules: {
    // Site institucional na raiz: HTML gerado no build (rápido e bom para o Google).
    '/': { prerender: true },
    '/login': { ssr: false },
    '/forgot-password': { ssr: false },
    '/reset-password': { ssr: false },
    '/app/**': { ssr: false },
    // Área do cliente: também só no navegador (sessão por cookie, como o painel).
    '/portal': { ssr: false },
    '/portal/**': { ssr: false },
    // /api/** e /admin/queues/** vão para a API em Go, por rotas do servidor do
    // Nuxt (server/routes), e não por "proxy" aqui: assim conseguimos corrigir
    // o cabeçalho X-Forwarded-For antes de repassar (ver server/utils/api-proxy.ts).
  },

  devServer: {
    // O servidor de desenvolvimento só aceita "localhost" por segurança
    // (páginas e a conexão de hot reload). Liberamos o vhost local servido
    // pelo Caddy (ver Caddyfile na raiz do projeto).
    allowedHosts: ['ceasa-fruit.test'],
  },

  compatibilityDate: '2026-11-01',
})
