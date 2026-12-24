/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_UKAR_BASE_URL?: string
  readonly VITE_UKAR_API_TOKEN?: string
  readonly VITE_UKAR_WORKSPACE_ID?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}
