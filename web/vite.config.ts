import { defineConfig } from 'vitest/config'
import { svelte } from '@sveltejs/vite-plugin-svelte'

// In `pnpm dev` the page is served by Vite and /api is proxied to the local
// daemon, so the pairing link from `tofu pair` works with the port swapped.
const daemon = process.env.TOFU_API ?? 'http://127.0.0.1:47800'

export default defineConfig({
  plugins: [svelte()],
  server: { proxy: { '/api': { target: daemon, ws: true, changeOrigin: false } } },
  build: { target: 'es2022', chunkSizeWarningLimit: 900 },
  test: { include: ['src/**/*.test.ts'] },
})
