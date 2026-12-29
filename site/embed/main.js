import './storage.js';
import { createApp, nextTick } from 'vue';
import { Preview, reset } from '../../apps/airedale-web/src/preview/app.ts';

// Scenario numbers in the synthetic preview are one-based.
const scenarios = {
  'tab-desk': 5,
  'tab-detail': 4,
  'tab-review': 7,
  'tab-monitor': 8,
  'tab-intake': 3,
};
const app = document.getElementById('app');
window.showFeature = (id) => {
  // The demo focuses its heading on navigation. Keep focus on the website tab.
  app.inert = true;
  reset(scenarios[id] - 1);
  nextTick(() => { app.inert = false; });
};

const selected = window.frameElement?.closest('[role="tabpanel"]')?.getAttribute('aria-labelledby');
window.showFeature(selected || 'tab-desk');
createApp(Preview).mount(app);
