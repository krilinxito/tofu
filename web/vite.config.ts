import { defineConfig } from 'vitest/config'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createReadStream, readdirSync, readFileSync } from 'node:fs'
import { basename, join } from 'node:path'
import type { Plugin } from 'vite'

// In `pnpm dev` the page is served by Vite and /api is proxied to the local
// daemon, so the pairing link from `tofu pair` works with the port swapped.
const daemon = process.env.TOFU_API ?? 'http://127.0.0.1:47800'

// pdf.js loads these by name when a PDF needs them: fonts that aren't in the
// file, Asian text, and the decoders for JPEG 2000, JBIG2 and ICC colours.
const PDF_PARTS = ['cmaps', 'standard_fonts', 'wasm', 'iccs']
function pdfParts(): Plugin {
  const root = join(import.meta.dirname, 'node_modules/pdfjs-dist')
  return {
    name: 'pdf-parts',
    generateBundle() {
      for (const dir of PDF_PARTS)
        for (const f of readdirSync(join(root, dir)))
          this.emitFile({ type: 'asset', fileName: `pdf/${dir}/${f}`, source: readFileSync(join(root, dir, f)) })
    },
    configureServer(server) {
      server.middlewares.use('/pdf', (req, res, next) => {
        const [dir, file] = (req.url ?? '').slice(1).split('/')
        if (!PDF_PARTS.includes(dir) || !file) return next()
        createReadStream(join(root, dir, basename(file))).on('error', () => next()).pipe(res)
      })
    },
  }
}

export default defineConfig({
  plugins: [svelte(), pdfParts()],
  server: { proxy: { '/api': { target: daemon, ws: true, changeOrigin: false } } },
  build: { target: 'es2022', chunkSizeWarningLimit: 900 },
  test: { include: ['src/**/*.test.ts'] },
})
