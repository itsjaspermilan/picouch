import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vite'

// The built UI is embedded into the picouchd binary.
export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: '../daemon/internal/web/dist',
    emptyOutDir: true,
  },
  server: {
    proxy: { '/api': 'http://localhost:8099' },
  },
})
