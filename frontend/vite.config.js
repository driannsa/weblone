import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { VitePWA } from 'vite-plugin-pwa'

export default defineConfig({
  plugins: [
    vue(),
    // PWA (§2.4): the app shell precaches; ALL API and image
    // traffic is network-only — the service worker never serves
    // stale catalog data or pages.
    VitePWA({
      registerType: 'autoUpdate',
      manifest: {
        name: 'weebclone',
        short_name: 'weebclone',
        description: 'A personal manga reader merging multiple sources into one catalog.',
        theme_color: '#F9F8F6',
        background_color: '#F9F8F6',
        display: 'standalone',
        start_url: '/',
        icons: [
          { src: '/icon-192.png', sizes: '192x192', type: 'image/png' },
          { src: '/icon-512.png', sizes: '512x512', type: 'image/png' },
        ],
      },
      workbox: {
        globPatterns: ['**/*.{js,css,html,png,webp,woff2}'],
        navigateFallback: '/index.html',
        navigateFallbackDenylist: [/^\/api\//, /^\/img(\?|$)/, /^\/metrics$/],
        runtimeCaching: [
          { urlPattern: /\/api\//, handler: 'NetworkOnly' },
          { urlPattern: /\/img(\?|$)/, handler: 'NetworkOnly' },
          { urlPattern: /\/metrics$/, handler: 'NetworkOnly' },
        ],
      },
    }),
  ],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:8078',
      '/img': 'http://127.0.0.1:8078',
    },
  },
})
