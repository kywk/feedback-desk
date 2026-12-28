import { defineConfig } from 'vite'

// Every component uses setup(). Drop the unused Options API runtime.
export default defineConfig({
  define: { __VUE_OPTIONS_API__: false },
})
