import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import { VitePWA } from 'vite-plugin-pwa'

export default defineConfig(({ mode }) => {
  const isPWA = mode === 'pwa'

  return {
    plugins: [
      vue(),
      tailwindcss(),
      ...(isPWA
        ? [
            VitePWA({
              strategies: 'injectManifest',
              srcDir: 'src',
              filename: 'sw.ts',
              registerType: 'autoUpdate',
              workbox: {
                navigateFallbackDenylist: [/^\/api\//],
              },
              manifest: {
                name: 'ASIC Monitor',
                short_name: 'ASIC Monitor',
                start_url: '/',
                display: 'standalone',
                theme_color: '#121316',
                background_color: '#121316',
                icons: [
                  { src: '/pwa-192.png', sizes: '192x192', type: 'image/png' },
                  { src: '/pwa-512.png', sizes: '512x512', type: 'image/png' },
                ],
              },
            }),
          ]
        : []),
    ],
    server: {
      port: 5173,
      proxy: {
        '/api': {
          target: 'http://localhost:8443',
          changeOrigin: true,
          ws: true, // проксирует и WebSocket (/api/v1/ws/control), и SSE (/api/v1/stream)
        },
      },
    },
    build: {
      outDir: 'dist',
      emptyOutDir: true,
    },
  }
})