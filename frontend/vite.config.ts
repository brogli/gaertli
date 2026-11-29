import { fileURLToPath } from 'node:url'
import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import wails from '@wailsio/runtime/plugins/vite'
import VueI18nPlugin from '@intlify/unplugin-vue-i18n/vite'

// devServerCsp lets the dev server's pages reach its HMR websocket. Under
// wails3 dev a page's origin is wails://localhost:<port>, which 'self' does
// not match for ws:. Builds keep index.html's policy as it is.
function devServerCsp(): Plugin {
  return {
    name: 'dev-server-csp',
    apply: 'serve',
    transformIndexHtml: (html, { server }) => {
      const policy = "default-src 'self';"
      if (!html.includes(policy)) throw new Error(`index.html has no "${policy}" to extend`)
      const port = server?.config.server.port
      return html.replace(policy, `${policy} connect-src 'self' ws://localhost:${port};`)
    },
  }
}

export default defineConfig(({ mode }) => ({
  server: {
    host: '127.0.0.1',
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  // The bundle is embedded in the binary and loaded from local disk, so a
  // large chunk costs no download; the main window needs CodeMirror and
  // OpenVue at startup anyway.
  build: { chunkSizeWarningLimit: 2000 },
  // Precompiles src/locales/*.json to message functions and bundles
  // vue-i18n's runtime-only build on a production build, so no message
  // string is ever compiled with eval at runtime (CSP-safe).
  plugins: [
    devServerCsp(),
    vue(),
    tailwindcss(),
    wails('./bindings'),
    VueI18nPlugin({
      include: [fileURLToPath(new URL('./src/locales/**', import.meta.url))],
    }),
  ],
  // e2e mode: swap the generated internal/app bindings (Facade, AppService,
  // SettingsService) for a mock backed by canned fixtures, so Playwright
  // drives the real Vue app without a live Go core. A RegExp match, not a
  // literal path, because the bindings import's `../..` prefix differs by
  // caller depth.
  resolve: {
    alias: [
      { find: '@', replacement: fileURLToPath(new URL('./src', import.meta.url)) },
      ...(mode === 'e2e'
        ? [
            {
              find: /(\.\.\/)+bindings\/github\.com\/brogli\/gaertli\/internal\/app$/,
              replacement: fileURLToPath(
                new URL('./src/testing/e2e-mock-bindings.ts', import.meta.url),
              ),
            },
          ]
        : []),
    ],
  },
}))
