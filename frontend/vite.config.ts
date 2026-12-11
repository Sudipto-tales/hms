import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

// API_PROXY_TARGET is set by docker-compose (http://api:8080); falls back to a local API.
const apiTarget = process.env.API_PROXY_TARGET ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react()],
  test: { environment: 'jsdom', environmentOptions: { jsdom: { url: 'http://admin.localhost:5173' } }, setupFiles: './src/test/setup.ts', restoreMocks: true },
  server: {
    host: true,
    port: 5173,
    strictPort: true,
    // tenant subdomains in development: sun.localhost:5173, admin.localhost:5173
    allowedHosts: ['.localhost'],
    proxy: {
      '/api': {
        target: apiTarget,
        changeOrigin: false,
        // The API finds the hospital by Origin, which browsers leave off same-origin reads.
        // Live, the API has its own address, so they always send it.
        configure: (proxy) => {
          proxy.on('proxyReq', (out, req) => {
            if (!req.headers.origin && req.headers.host) out.setHeader('origin', `http://${req.headers.host}`)
          })
        },
      },
    },
    watch: { usePolling: !!process.env.VITE_POLL },
  },
})
