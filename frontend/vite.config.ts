import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { defineConfig, type Plugin, type Rolldown } from 'vite'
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

// elkjs is EPL-2.0, which forbids removing its notices; minification strips
// its licence headers, so its chunk gets them back as a banner.
const elkjsChunk = 'elkjs'
const elkjsModule = /[\\/]node_modules[\\/]elkjs[\\/]/
const elkjsLicenceHeader = /\/\*{5,}[^]*?Eclipse Public License 2\.0[^]*?\*{5,}\//g

async function elkjsBanner(chunk: Rolldown.RenderedChunk): Promise<string> {
  if (chunk.name !== elkjsChunk) return ''
  const headers = new Set<string>()
  for (const id of chunk.moduleIds) {
    for (const header of (await readFile(id, 'utf8')).match(elkjsLicenceHeader) ?? []) {
      headers.add(header.replace('/*', '/*!'))
    }
  }
  return [...headers].join('\n')
}

// requireElkjsLicence fails the build when a shipped chunk carries elkjs's
// layout code without its licence notice.
function requireElkjsLicence(): Plugin {
  return {
    name: 'require-elkjs-licence',
    apply: 'build',
    writeBundle(_, bundle) {
      for (const file of Object.values(bundle)) {
        if (
          file.type === 'chunk' &&
          file.moduleIds.some((id) => elkjsModule.test(id)) &&
          !file.code.includes('Eclipse Public License 2.0')
        ) {
          this.error(`${file.fileName} ships elkjs without its licence notice`)
        }
      }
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
  build: {
    chunkSizeWarningLimit: 2000,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [{ name: elkjsChunk, test: elkjsModule }],
        },
        postBanner: elkjsBanner,
      },
    },
  },
  // Precompiles src/locales/*.json to message functions and bundles
  // vue-i18n's runtime-only build on a production build, so no message
  // string is ever compiled with eval at runtime (CSP-safe).
  plugins: [
    devServerCsp(),
    requireElkjsLicence(),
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
