const values = new Map();
window.embedStorage = {
  getItem: (key) => values.get(key) ?? null,
  setItem: (key, value) => values.set(key, value),
  removeItem: (key) => values.delete(key),
};

// The website chooses the language: ?lang= at first, then set(). Nothing is stored.
// It follows the contract of theme.js, which the light website does not load.
let language = new URLSearchParams(location.search).get('lang') === 'en' ? 'en' : 'zh-TW';
document.documentElement.lang = language;
window.dogstackLocale = {
  get value() { return language; },
  set(next) {
    language = next === 'en' ? 'en' : 'zh-TW';
    document.documentElement.lang = language;
    dispatchEvent(new CustomEvent('dogstack:locale', { detail: { value: language } }));
  },
};
