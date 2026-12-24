import { defineConfig, type ProxyOptions } from 'vite'

// The core refuses calls from any origin but its own: drop the forwarded Origin so the proxy looks like a local
// client (vault 11-Domain-Reference/Loopback-API-Guard.md, CD-SEC-LOOPBACK-API-HOST-ORIGIN-GUARD).
const toCore: ProxyOptions = {
  target: 'http://127.0.0.1:6583',
  changeOrigin: true,
  configure: (proxy) => {
    proxy.on('proxyReq', (proxyReq) => {
      proxyReq.removeHeader('origin')
    })
  },
}

export default defineConfig({
  base: '/web/',
  build: {
    outDir: '../internal/infra/webui/spa',
    emptyOutDir: true,
    rollupOptions: {
      input: 'index.html',
    },
  },
  server: {
    port: 5173,
    // Dev proxy to the local ukar-core so the SPA works with `npm run dev`
    // without configuring VITE_UKAR_BASE_URL. The SPA calls /tools/* (toolPost),
    // /swarm/* and /a2a/* (SSE); same-origin in production via the Go server.
    proxy: {
      '/tools': toCore,
      '/swarm': toCore,
      '/a2a': toCore,
      '/sse': toCore,
    },
  },
})
