import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import path from 'node:path'

const apiTarget = process.env.VITE_API_TARGET || 'http://127.0.0.1:8088'
const appMode = process.env.VITE_APP_MODE || 'all'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    rollupOptions:
      appMode === 'desk'
        ? undefined
        : {
            input: {
              main: path.resolve(__dirname, 'index.html'),
              embed: path.resolve(__dirname, 'embed.html'),
            },
          },
  },
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
      '@vera/ui': path.resolve(__dirname, '../packages/ui/src'),
      clsx: path.resolve(__dirname, './node_modules/clsx'),
      'tailwind-merge': path.resolve(__dirname, './node_modules/tailwind-merge'),
    },
    dedupe: ['react', 'react-dom'],
  },
  server: {
    port: 5173,
    host: '127.0.0.1',
    proxy: {
      '/api': {
        target: apiTarget,
        changeOrigin: true,
      },
      '/.well-known': {
        target: apiTarget,
        changeOrigin: true,
      },
      '/widget.js': {
        target: apiTarget,
        changeOrigin: true,
      },
      '/vera-widget.js': {
        target: apiTarget,
        changeOrigin: true,
      },
      '/healthz': {
        target: apiTarget,
        changeOrigin: true,
      },
      '/readyz': {
        target: apiTarget,
        changeOrigin: true,
      },
    },
  },
})
