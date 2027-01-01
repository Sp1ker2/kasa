// One Nuxt application serves three kinds of pages:
//
//   the shop window   rendered on the server: fast first paint, and search
//                     engines and link previews see the events
//   the cabinets      /admin and /platform, rendered in the browser only:
//                     private pages gain nothing from server rendering
//   the API           /api/* is passed on to the Go server, so the browser
//                     talks to one origin and the session cookie needs no CORS
export default defineNuxtConfig({
  compatibilityDate: '2026-12-01',
  devtools: { enabled: false },
  css: ['~/assets/css/main.css'],

  runtimeConfig: {
    // Where the Nuxt server itself reaches the API (NUXT_API_BASE).
    apiBase: 'http://127.0.0.1:8300',
    public: {
      // The platform's own host, as the browser sees it (NUXT_PUBLIC_ROOT_DOMAIN).
      rootDomain: 'kasa.localhost:3000',
      // Where the test bank's control page lives; empty with a real provider.
      bankUrl: 'http://bank.localhost:8310',
    },
  },

  routeRules: {
    '/admin/**': { ssr: false },
    '/platform/**': { ssr: false },
    '/order/**': { ssr: false }, // a private link: nothing to index
    '/t/**': { ssr: false },
  },

  // Headers of every page of the built site. Scripts, styles, fonts and
  // requests: only from our own address. The page may not be put in a
  // frame. Nuxt starts with a small inline script, hence 'unsafe-inline'
  // for scripts: see SECURITY.md.
  $production: {
    routeRules: {
      '/**': {
        headers: {
          'Content-Security-Policy':
            "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; " +
            "connect-src 'self'; media-src 'self' blob:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'",
          'X-Content-Type-Options': 'nosniff',
          'X-Frame-Options': 'DENY',
          'Referrer-Policy': 'strict-origin-when-cross-origin',
          'Permissions-Policy': 'camera=(self), microphone=(), geolocation=(), payment=()',
        },
      },
    },
  },

  nitro: {
    routeRules: {
      '/api/**': { proxy: `${process.env.NUXT_API_BASE || 'http://127.0.0.1:8300'}/api/**` },
    },
  },

  app: {
    head: {
      htmlAttrs: { lang: 'uk' },
      title: 'Каса',
      meta: [
        { name: 'viewport', content: 'width=device-width, initial-scale=1' },
        { name: 'theme-color', content: '#f6f2ea', media: '(prefers-color-scheme: light)' },
        { name: 'theme-color', content: '#141311', media: '(prefers-color-scheme: dark)' },
      ],
      link: [{ rel: 'icon', type: 'image/svg+xml', href: '/favicon.svg' }],
    },
    pageTransition: { name: 'page', mode: 'out-in' },
  },

  typescript: { strict: true },
})
