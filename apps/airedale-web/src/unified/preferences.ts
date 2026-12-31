import { defineComponent, h, onMounted, onUnmounted, ref } from 'vue'
import { icon } from './icons.ts'
import { copy } from '../locales/preferences.ts'
import { locale } from '../locale.ts'

type Choice = 'system' | 'light' | 'dark'
declare global {
  interface Window { dogstackTheme?: { readonly choice: Choice; readonly dark: boolean; set(choice: Choice): void } }
}

const preference = <K extends string>(id: string, label: string, options: readonly [K, string][], current: K, change: (value: K) => void) =>
  h('div', { class: 'ds-pref' }, [
    h('span', { id }, label),
    h('div', { class: 'ds-switch', role: 'group', 'aria-labelledby': id }, options.map(([value, text]) => h('button', {
      key: value, type: 'button', class: 'ds-option', 'aria-pressed': value === current, onClick: () => change(value),
    }, text))),
  ])

// The rows of the one theme and language menu. theme.js owns both choices.
// The website embed has a fixed theme and therefore no theme row.
export const Preferences = defineComponent({
  setup() {
    const theme = window.dogstackTheme
    const choice = ref(theme?.choice)
    const update = () => { choice.value = theme?.choice }
    onMounted(() => window.addEventListener('dogstack:theme', update))
    onUnmounted(() => window.removeEventListener('dogstack:theme', update))
    const language = window.dogstackLocale
    return () => [
      theme && choice.value && preference('pref-theme', copy.theme,
        [['system', copy.system], ['light', copy.light], ['dark', copy.dark]], choice.value, value => theme.set(value)),
      // Each language keeps its own name, so its readers find it.
      language && preference('pref-language', copy.language,
        [['zh-TW', '繁體中文'], ['en', 'English']], locale.value, value => language.set(value)),
    ]
  },
})

// Pages without a sidebar: login, public reports, lookup and the workspace choice. The button waits for the shared styles, which
// load after the first paint.
export const DisplayButton = defineComponent({
  setup() {
    const ready = ref(false)
    onMounted(() => import('@airedale/ui/dogstack.css').then(() => { ready.value = true }, () => {}))
    return () => ready.value && window.dogstackTheme ? [
      h('button', { type: 'button', class: 'ds-prefs-button', popovertarget: 'prefs' }, [icon('sliders'), copy.display]),
      h('div', { class: 'ds-prefs', id: 'prefs', popover: 'auto' }, [h(Preferences)]),
    ] : null
  },
})
