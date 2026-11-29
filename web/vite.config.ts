import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Dev: `npm run dev` proxies API/WebSocket calls to the Go server on :8080.
export default defineConfig({
  plugins: [vue()],
  build: { outDir: '../server/web/dist', emptyOutDir: true, chunkSizeWarningLimit: 2000 },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://127.0.0.1:8080', ws: true },
      '/ws': { target: 'http://127.0.0.1:8080', ws: true },
    },
  },
})
