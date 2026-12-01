import { defineConfig } from 'vite'
import { resolve } from 'node:path'

// The download worker is a classic script at the site root (/sw.js) so its scope covers the whole origin.
// Built after the pages, into the same directory, without emptying it.
export default defineConfig({
  publicDir: false,
  build: {
    outDir: '../internal/ui/dist',
    emptyOutDir: false,
    copyPublicDir: false,
    lib: { entry: resolve(import.meta.dirname, 'src/sw/sw.js'), formats: ['iife'], name: 'dropbridgeSW', fileName: () => 'sw.js' },
  },
})
