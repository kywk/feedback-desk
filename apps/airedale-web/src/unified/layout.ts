import { h, type VNodeChild } from 'vue'
import { icon, type Icon } from './icons.ts'

export type Tab<K extends string> = { key: K; label: string; icon?: Icon; alert?: string }
const face = (item: { label: string; icon?: Icon; alert?: string }) => item.icon ? [
  icon(item.icon), item.label,
  item.alert && h('span', { class: 'tab-alert', role: 'img', 'aria-label': item.alert, title: item.alert }, [icon('alert')]),
] : item.label

// On a narrow screen the selected tab may start outside the scrolling strip.
const reveal = (selected: boolean) => selected
  ? { onVnodeMounted: ({ el }: { el: unknown }) => (el as HTMLElement).scrollIntoView?.({ block: 'nearest', inline: 'nearest' }) } : {}

// Tabs that switch content in place. Pair the list with tabPanel() and the same id.
// With `separate`, the caller keeps one panel per tab mounted as id-panel-key.
export function tabList<K extends string>(id: string, label: string, items: readonly Tab<K>[], current: K, change: (key: K) => void, separate = false) {
  function move(event: KeyboardEvent) {
    const at = items.findIndex(item => item.key === current)
    const to = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: items.length - 1 }[event.key]
    if (to === undefined) return
    event.preventDefault()
    const next = (to + items.length) % items.length
    const buttons = (event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role=tab]')
    if (buttons[next]?.disabled) return
    change(items[next].key)
    buttons[next]?.focus()
  }
  return h('div', { class: 'ds-tabs', role: 'tablist', 'aria-label': label, onKeydown: move }, items.map(item => {
    const selected = item.key === current
    return h('button', {
      key: item.key, type: 'button', class: 'ds-tab', role: 'tab', id: id + '-tab-' + item.key,
      'aria-selected': selected, 'aria-controls': id + '-panel' + (separate ? '-' + item.key : ''), tabindex: selected ? 0 : -1,
      onClick: () => { if (!selected) change(item.key) }, ...reveal(selected),
    }, face(item))
  }))
}
// One panel per list. Its name follows the selected tab.
export const tabPanel = (id: string, current: string, children: VNodeChild[]) =>
  h('div', { class: 'stack', role: 'tabpanel', id: id + '-panel', 'aria-labelledby': id + '-tab-' + current }, children)

// Tabs with their own address.
export const tabLinks = <K extends string>(label: string, items: readonly (Tab<K> & { href: string })[], current: K) =>
  h('nav', { class: 'ds-tabs', 'aria-label': label }, items.map(item => h('a', {
    key: item.key, class: 'ds-tab', href: item.href, 'aria-current': item.key === current ? 'page' : undefined,
    ...reveal(item.key === current),
  }, face(item))))

// The same data in another presentation.
export const viewSwitch = <K extends string>(label: string, items: readonly Tab<K>[], current: K, change: (key: K) => void, disabled = false) =>
  h('div', { class: 'ds-switch', role: 'group', 'aria-label': label }, items.map(item => h('button', {
    key: item.key, type: 'button', class: 'ds-option', disabled, 'aria-pressed': item.key === current, onClick: () => change(item.key),
  }, face(item))))

export const iconButton = (name: Icon, label: string, onClick: (event: MouseEvent) => void, disabled = false, className = 'icon-button') =>
  h('button', { type: 'button', class: className, 'aria-label': label, title: label, disabled, onClick }, [icon(name)])

export const facts = (rows: [string, VNodeChild][]) =>
  h('dl', { class: 'ds-facts' }, rows.flatMap(([name, value]) => [h('dt', name), h('dd', [value])]))

// The input owns unsubmitted text. Typing should not render every card.
export function searchDraft(value = '') {
  return {
    get value() { return value },
    clear() { value = '' },
    input(placeholder: string, label = placeholder) {
      return h('input', { type: 'search', placeholder, 'aria-label': label, value,
        onInput: (e: Event) => { value = (e.target as HTMLInputElement).value } })
    },
  }
}
