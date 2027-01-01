/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_APP_MODE?: 'visitor' | 'desk' | 'all'
  readonly VITE_API_TARGET?: string
  readonly VITE_ENABLE_OPS_TOOLS?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
