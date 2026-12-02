/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** The web app's version and commit, set when the image is built (Dockerfile build arguments). */
  readonly VITE_APP_VERSION?: string;
  readonly VITE_APP_COMMIT?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
