import {defineConfig, type Plugin} from 'vite'
import vue from '@vitejs/plugin-vue'

const PRODUCTION_CSP =
  "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; base-uri 'self'; form-action 'none';"

// Apply strict CSP only to production builds so `wails dev` / Vite HMR WebSockets stay functional.
function sakenProductionCsp(): Plugin {
  return {
    name: 'saken-production-csp',
    apply: 'build',
    transformIndexHtml() {
      return [
        {
          tag: 'meta',
          attrs: {
            'http-equiv': 'Content-Security-Policy',
            content: PRODUCTION_CSP,
          },
          injectTo: 'head-prepend',
        },
      ]
    },
  }
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [vue(), sakenProductionCsp()],
  build: {
    target: 'es2022',
    rollupOptions: {
      output: {
        manualChunks: {
          'vue-vendor': ['vue'],
          'icons-vendor': ['lucide-vue-next'],
        },
      },
    },
  },
})
