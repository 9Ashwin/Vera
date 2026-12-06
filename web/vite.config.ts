import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import path from 'node:path'

const apiTarget = process.env.VITE_API_TARGET || 'http://127.0.0.1:8088'
const appMode = process.env.VITE_APP_MODE || 'all'

const VISITOR_I18N_SECTIONS = new Set([
  'common',
  'embed',
  'minimap',
  'nav',
  'order',
  'storefront',
  'visitor',
  'wb',
])

const REACT_PACKAGES = new Set(['react', 'react-dom', 'react-router', 'react-router-dom', 'scheduler'])
const MARKDOWN_EXACT_PACKAGES = new Set([
  'react-markdown',
  'unified',
  'vfile',
  'vfile-message',
  'property-information',
  'ccount',
  'comma-separated-tokens',
  'space-separated-tokens',
  'decode-named-character-reference',
  'character-entities',
  'trim-lines',
  'devlop',
  'markdown-table',
  'zwitch',
  'longest-streak',
  'bail',
  'is-plain-obj',
  'trough',
  'html-url-attributes',
  'style-to-js',
  'style-to-object',
  'inline-style-parser',
  'trim-trailing-lines',
  'stringify-entities',
  'escape-string-regexp',
  'estree-util-is-identifier-name',
])

function extractPackageName(id: string): string | null {
  const norm = id.replace(/\\/g, '/')
  const idx = norm.lastIndexOf('node_modules/')
  if (idx < 0) return null
  const sub = norm.slice(idx + 'node_modules/'.length)
  const parts = sub.split('/')
  if (parts[0].startsWith('@') && parts.length > 1) {
    return `${parts[0]}/${parts[1]}`
  }
  return parts[0] || null
}

function i18nSurfaceFilter(mode: string): Plugin {
  return {
    name: 'vera-i18n-surface-filter',
    enforce: 'pre',
    transform(code, id) {
      if (mode !== 'visitor' && mode !== 'desk') return null
      const norm = id.replace(/\\/g, '/')
      if (!/\/src\/i18n\/locales\/(en|zh)\.json$/.test(norm)) return null
      const parsed = JSON.parse(code) as Record<string, unknown>
      const filtered: Record<string, unknown> = {}
      for (const [key, val] of Object.entries(parsed)) {
        if (mode === 'visitor' ? VISITOR_I18N_SECTIONS.has(key) : key !== 'storefront') {
          filtered[key] = val
        }
      }
      return { code: JSON.stringify(filtered), map: null }
    },
  }
}

function manualVendorChunk(id: string): string | undefined {
  const pkg = extractPackageName(id)
  if (!pkg) return undefined
  if (REACT_PACKAGES.has(pkg)) return 'react-vendor'
  if (pkg.startsWith('@ag-ui/') || pkg === 'rxjs' || pkg === 'zod') return 'agui-vendor'
  if (
    MARKDOWN_EXACT_PACKAGES.has(pkg) ||
    pkg.startsWith('remark-') ||
    pkg.startsWith('rehype-') ||
    pkg.startsWith('mdast-') ||
    pkg.startsWith('micromark') ||
    pkg.startsWith('hast-') ||
    pkg.startsWith('unist-')
  ) {
    return 'markdown-vendor'
  }
  if (pkg === 'lucide-react') return 'icons-vendor'
  return undefined
}

export default defineConfig({
  cacheDir: `node_modules/.vite-${appMode}`,
  plugins: [i18nSurfaceFilter(appMode), react(), tailwindcss()],
  build: {
    rollupOptions: {
      ...(appMode === 'desk'
        ? {}
        : {
            input: {
              main: path.resolve(__dirname, 'index.html'),
              embed: path.resolve(__dirname, 'embed.html'),
            },
          }),
      output: {
        manualChunks: manualVendorChunk,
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
