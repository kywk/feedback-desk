import { defineComponent, h, onMounted, onUnmounted, ref } from 'vue'
import { icon } from './icons.ts'

type Choice = 'system' | 'light' | 'dark'
declare global {
  interface Window { dogstackTheme?: { readonly choice: Choice; readonly dark: boolean; set(choice: Choice): void } }
}
const themes: [Choice, string][] = [['system', '系統'], ['light', '淺色'], ['dark', '深色']]

const preference = <K extends string>(id: string, label: string, options: readonly [K, string][], current: K, change: (value: K) => void) =>
  h('div', { class: 'ds-pref' }, [
    h('span', { id }, label),
    h('div', { class: 'ds-switch', role: 'group', 'aria-labelledby': id }, options.map(([value, text]) => h('button', {
      key: value, type: 'button', class: 'ds-option', 'aria-pressed': value === current, onClick: () => change(value),
    }, text))),
  ])

// The rows of the one theme and language menu. Add the language row below the theme.
// theme.js owns the choice. Without it, as in the website embed, the theme is fixed.
export const Preferences = defineComponent({
  setup() {
    const theme = window.dogstackTheme
    const choice = ref(theme?.choice)
    const update = () => { choice.value = theme?.choice }
    onMounted(() => window.addEventListener('dogstack:theme', update))
    onUnmounted(() => window.removeEventListener('dogstack:theme', update))
    return () => [
      theme && choice.value && preference('pref-theme', '主題', themes, choice.value, value => theme.set(value)),
    ]
  },
})

// The login page has no sidebar. The button waits for the shared styles, which
// load after the first paint.
export const LoginPreferences = defineComponent({
  setup() {
    const ready = ref(false)
    onMounted(() => import('@airedale/ui/dogstack.css').then(() => { ready.value = true }, () => {}))
    return () => ready.value && window.dogstackTheme ? [
      h('button', { type: 'button', class: 'ds-prefs-button', popovertarget: 'prefs' }, [icon('設定'), '顯示設定']),
      h('div', { class: 'ds-prefs', id: 'prefs', popover: 'auto' }, [h(Preferences)]),
    ] : null
  },
})
