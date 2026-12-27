import { defineConfig } from 'vite'

// Only the explicit synthetic build uses this entry. Keep it outside the release tree.
export default defineConfig({
  cacheDir: '../../local/u104-vite',
  server: { hmr: false },
  build: {
    outDir: '../../local/u104-preview',
    rolldownOptions: { input: 'preview.html' },
  },
})
