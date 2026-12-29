import { fileURLToPath } from 'node:url';

const web = new URL('../../apps/airedale-web/', import.meta.url);

export default {
  root: fileURLToPath(new URL('../../site/embed/', import.meta.url)),
  resolve: {
    alias: { vue: fileURLToPath(new URL('node_modules/vue/dist/vue.runtime.esm-bundler.js', web)) },
  },
  // The embedded demo must never read or overwrite the full demo session.
  define: { sessionStorage: 'window.embedStorage' },
};
