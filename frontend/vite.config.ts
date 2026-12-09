import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// API_PROXY_TARGET is set by docker-compose (http://api:8080); falls back to a local API.
const apiTarget = process.env.API_PROXY_TARGET ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react()],
  server: {
    host: true,
    port: 5173,
    strictPort: true,
    // tenant subdomains in development: sun.localhost:5173, platform.localhost:5173
    allowedHosts: ['.localhost'],
    proxy: {
      '/api': { target: apiTarget, changeOrigin: false },
    },
    watch: { usePolling: !!process.env.VITE_POLL },
  },
})
